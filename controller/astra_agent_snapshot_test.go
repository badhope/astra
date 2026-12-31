package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func setupRuntimeSnapshotTest(t *testing.T) (root string, taskId int) {
	t.Helper()
	root = t.TempDir()
	old := astraAgentSnapshotRootOverride
	astraAgentSnapshotRootOverride = root
	t.Cleanup(func() { astraAgentSnapshotRootOverride = old })
	return root, 990001
}

func TestAstraRuntimeSnapshotManifestAndPathSafety(t *testing.T) {
	_, taskId := setupRuntimeSnapshotTest(t)
	sid := "001"
	dir, err := astraAgentRuntimeSnapshotDir(taskId, sid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.img"), []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("alpha"))
	files := []astraAgentRuntimeSnapshotFile{{Path: "a.img", Size: 5, SHA256: hex.EncodeToString(sum[:])}}
	if err := astraAgentSnapshotVerifyFiles(dir, files); err != nil {
		t.Fatalf("verify good files: %v", err)
	}
	m := &astraAgentRuntimeSnapshot{
		ID: sid, TaskID: taskId, Backend: "criu", CreatedAt: 123, Files: files, RestoreStatus: "created",
	}
	if err := astraAgentSnapshotWriteManifest(taskId, m); err != nil {
		t.Fatal(err)
	}
	got, err := astraAgentSnapshotReadManifest(taskId, sid)
	if err != nil || got.ID != sid || len(got.Files) != 1 || got.Files[0].SHA256 != files[0].SHA256 {
		t.Fatalf("read manifest=%+v err=%v", got, err)
	}
	list, err := astraAgentSnapshotList(taskId)
	if err != nil || len(list) != 1 || list[0].ID != sid {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	// 路径逃逸与非法清单必须拒绝。
	for _, bad := range []string{"../evil", "sub/a.img", "", ".", "runtime-snapshot.json"} {
		if astraAgentSnapshotValidFileName(bad) {
			t.Fatalf("bad filename accepted: %q", bad)
		}
	}
	if _, err := astraAgentRuntimeSnapshotDir(taskId, "../001"); err == nil {
		t.Fatal("invalid snapshot id must be rejected")
	}
	badEntries := [][]astraAgentRuntimeSnapshotFile{
		{},
		{{Path: "../evil", Size: 1, SHA256: strings.Repeat("a", 64)}},
		{{Path: "a.img", Size: -1, SHA256: strings.Repeat("a", 64)}},
		{{Path: "a.img", Size: 5, SHA256: "not-a-sha"}},
		{{Path: "a.img", Size: 5, SHA256: strings.Repeat("a", 64)}, {Path: "a.img", Size: 5, SHA256: strings.Repeat("a", 64)}},
	}
	for _, bad := range badEntries {
		if err := astraAgentSnapshotValidateEntries(bad); err == nil {
			t.Fatalf("invalid manifest entries accepted: %#v", bad)
		}
	}
	// 篡改内容后校验失败，且恢复流程应把状态记为 failed。
	if err := os.WriteFile(filepath.Join(dir, "a.img"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentRestoreRuntimeSnapshot(taskId, sid); err == nil {
		t.Fatal("tampered snapshot restore must fail")
	}
	got, err = astraAgentSnapshotReadManifest(taskId, sid)
	if err != nil || got.RestoreStatus != "failed" || !strings.Contains(got.LastError, "SHA256") {
		t.Fatalf("tampered restore status=%+v err=%v", got, err)
	}
	// 符号链接文件不能被当作普通快照文件。
	if err := os.Remove(filepath.Join(dir, "a.img")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "a.img")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := astraAgentSnapshotHashFile(filepath.Join(dir, "a.img")); err == nil {
		t.Fatal("symlink snapshot file must be rejected")
	}
}

func TestAstraRuntimeSnapshotCRIUBackend(t *testing.T) {
	_, taskId := setupRuntimeSnapshotTest(t)
	scriptDir := t.TempDir()
	logPath := filepath.Join(scriptDir, "criu.log")
	script := filepath.Join(scriptDir, "fake-criu")
	body := `#!/bin/sh
echo "$@" >> "$FAKE_CRIU_LOG"
cmd="$1"; shift
dir=""
while [ $# -gt 0 ]; do
  case "$1" in
    -D) dir="$2"; shift 2;;
    *) shift;;
  esac
done
if [ "$cmd" = "dump" ]; then
  if [ "${FAKE_CRIU_FAIL_DUMP:-}" = "1" ]; then echo "dump boom" >&2; exit 1; fi
  printf 'inventory' > "$dir/inventory.img"
  printf 'pages-data' > "$dir/pages-1.img"
  exit 0
fi
if [ "$cmd" = "restore" ]; then
  if [ "${FAKE_CRIU_FAIL_RESTORE:-}" = "1" ]; then echo "restore boom" >&2; exit 1; fi
  exit 0
fi
exit 2
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(astraAgentSnapshotBackendEnv, "criu")
	t.Setenv(astraAgentSnapshotCRIUBinEnv, script)
	t.Setenv("FAKE_CRIU_LOG", logPath)

	m, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{PID: 4242, Name: "criu-test"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Backend != "criu" || len(m.Files) != 2 || m.Files[0].Path != "inventory.img" || m.Files[1].Path != "pages-1.img" {
		t.Fatalf("criu manifest wrong: %+v", m)
	}
	dir, _ := astraAgentRuntimeSnapshotDir(taskId, m.ID)
	logData, _ := os.ReadFile(logPath)
	wantDump := fmt.Sprintf("dump -t 4242 -D %s --shell-job --leave-running", dir)
	if !strings.Contains(string(logData), wantDump) {
		t.Fatalf("criu dump args wrong: %q want %q", string(logData), wantDump)
	}
	if len(m.RestoreCommand) < 3 || m.RestoreCommand[1] != "restore" || !strings.Contains(strings.Join(m.RestoreCommand, " "), "--shell-job -d") {
		t.Fatalf("restore command wrong: %#v", m.RestoreCommand)
	}
	restored, err := astraAgentRestoreRuntimeSnapshot(taskId, m.ID)
	if err != nil || restored.RestoreStatus != "restored" || restored.RestoredAt <= 0 {
		t.Fatalf("restore result=%+v err=%v", restored, err)
	}
	logData, _ = os.ReadFile(logPath)
	if !strings.Contains(string(logData), fmt.Sprintf("restore -D %s --shell-job -d", dir)) {
		t.Fatalf("criu restore args missing: %q", string(logData))
	}
	// dump 失败必须报错并清理残留，不写清单。
	t.Setenv("FAKE_CRIU_FAIL_DUMP", "1")
	failed, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{PID: 4243})
	if err == nil || failed != nil || !strings.Contains(err.Error(), "dump boom") {
		t.Fatalf("criu dump failure not reported: snap=%+v err=%v", failed, err)
	}
	if _, err := astraAgentSnapshotReadManifest(taskId, "002"); err == nil {
		t.Fatal("failed dump must not leave a manifest")
	}
	t.Setenv("FAKE_CRIU_FAIL_DUMP", "0")
	// restore 失败路径应把状态记为 failed 并返回错误。
	m2, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{PID: 4244})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CRIU_FAIL_RESTORE", "1")
	if _, err := astraAgentRestoreRuntimeSnapshot(taskId, m2.ID); err == nil || !strings.Contains(err.Error(), "restore boom") {
		t.Fatalf("criu restore failure not reported: %v", err)
	}
	got, err := astraAgentSnapshotReadManifest(taskId, m2.ID)
	if err != nil || got.RestoreStatus != "failed" || !strings.Contains(got.LastError, "restore boom") {
		t.Fatalf("restore failed status=%+v err=%v", got, err)
	}
	// 无 CRIU 二进制时返回明确的不可用错误，不静默降级。
	t.Setenv(astraAgentSnapshotCRIUBinEnv, filepath.Join(scriptDir, "no-such-criu"))
	if _, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{PID: 4245}); !errors.Is(err, errAstraRuntimeSnapshotUnavailable) {
		t.Fatalf("missing criu error=%v want unavailable", err)
	}
	// 无效 pid 必须拒绝。
	if _, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{PID: 1}); !errors.Is(err, errAstraRuntimeSnapshotInvalid) {
		t.Fatalf("pid 1 error=%v want invalid", err)
	}
}

func TestAstraMicroVMFirecrackerSnapshot(t *testing.T) {
	root, taskId := setupRuntimeSnapshotTest(t)
	sockDir, err := os.MkdirTemp("", "astra-fc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "fc.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var reqs []map[string]any
	var paths []string
	loadCount := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/snapshot/create", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		mu.Lock()
		reqs = append(reqs, body)
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		sp, _ := body["snapshot_path"].(string)
		mp, _ := body["mem_file_path"].(string)
		if sp == "" || mp == "" || !filepath.IsAbs(sp) || !filepath.IsAbs(mp) {
			http.Error(w, "bad paths", http.StatusBadRequest)
			return
		}
		_ = os.WriteFile(sp, []byte("vmstate-bytes"), 0o600)
		_ = os.WriteFile(mp, []byte("mem-bytes"), 0o600)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/snapshot/load", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		mu.Lock()
		reqs = append(reqs, body)
		paths = append(paths, r.Method+" "+r.URL.Path)
		loadCount++
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); _ = ln.Close() })
	t.Setenv(astraAgentSnapshotBackendEnv, "firecracker")
	t.Setenv(astraAgentSnapshotFirecrackerEnv, sock)

	m, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{Name: "fc-test"})
	if err != nil {
		t.Fatal(err)
	}
	if m.Backend != "firecracker" || len(m.Files) != 2 || m.Files[0].Path != "mem" || m.Files[1].Path != "vmstate" {
		t.Fatalf("firecracker manifest wrong: %+v", m)
	}
	dir, _ := astraAgentRuntimeSnapshotDir(taskId, m.ID)
	if !strings.HasPrefix(dir, root) {
		t.Fatalf("unexpected snapshot dir: %s", dir)
	}
	mu.Lock()
	if len(paths) != 1 || paths[0] != "PUT /snapshot/create" {
		t.Fatalf("create request paths=%v", paths)
	}
	createBody := reqs[0]
	if createBody["snapshot_type"] != "Full" || createBody["snapshot_path"] != filepath.Join(dir, "vmstate") || createBody["mem_file_path"] != filepath.Join(dir, "mem") {
		t.Fatalf("create body=%v", createBody)
	}
	mu.Unlock()
	restored, err := astraAgentRestoreRuntimeSnapshot(taskId, m.ID)
	if err != nil || restored.RestoreStatus != "restored" {
		t.Fatalf("firecracker restore=%+v err=%v", restored, err)
	}
	mu.Lock()
	if loadCount != 1 || len(paths) != 2 || paths[1] != "PUT /snapshot/load" {
		t.Fatalf("load requests=%v loadCount=%d", paths, loadCount)
	}
	loadBody := reqs[1]
	mb, _ := loadBody["mem_backend"].(map[string]any)
	if loadBody["snapshot_path"] != filepath.Join(dir, "vmstate") || loadBody["resume_vm"] != true ||
		mb == nil || mb["backend_path"] != filepath.Join(dir, "mem") || mb["backend_type"] != "File" {
		t.Fatalf("load body=%v", loadBody)
	}
	mu.Unlock()
	// 篡改 mem 后恢复必须在发 load 前失败。
	if err := os.WriteFile(filepath.Join(dir, "mem"), []byte("tampered-mem"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentRestoreRuntimeSnapshot(taskId, m.ID); err == nil {
		t.Fatal("tampered firecracker snapshot must fail")
	}
	mu.Lock()
	if loadCount != 1 {
		t.Fatalf("tampered snapshot must not call /snapshot/load, loadCount=%d", loadCount)
	}
	mu.Unlock()
	// socket 不存在时返回明确不可用错误。
	t.Setenv(astraAgentSnapshotFirecrackerEnv, filepath.Join(sockDir, "missing.sock"))
	if _, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{}); !errors.Is(err, errAstraRuntimeSnapshotUnavailable) {
		t.Fatalf("missing socket error=%v want unavailable", err)
	}
	// 未配置 socket 环境变量 fail-closed。
	t.Setenv(astraAgentSnapshotFirecrackerEnv, "")
	if _, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{}); !errors.Is(err, errAstraRuntimeSnapshotUnavailable) {
		t.Fatalf("empty socket error=%v want unavailable", err)
	}
}
