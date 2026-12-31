package controller

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

const astraAgentPDFExtractCode = `import sys
try:
    from pypdf import PdfReader
except Exception as e:
    print("PDF 解析库不可用: " + str(e)); sys.exit(2)
path=sys.argv[1]; start=int(sys.argv[2]); end=int(sys.argv[3]); maxc=int(sys.argv[4])
try:
    r=PdfReader(path)
except Exception as e:
    print("无法打开 PDF: " + str(e)); sys.exit(1)
total=len(r.pages)
if total<=0:
    print("PDF 没有可读取页面"); sys.exit(1)
if start<1: start=1
if end<=0 or end>total: end=total
if end<start:
    print("页码范围无效：共 %d 页" % total); sys.exit(1)
out=[]; size=0; trunc=False
for i in range(start-1, end):
    try:
        t=r.pages[i].extract_text() or ""
    except Exception as e:
        t="[本页提取失败: %s]" % e
    t=t.strip()
    part="=== 第 %d 页 ===\n%s" % (i+1, t)
    if size+len(part)>maxc:
        out.append(part[:max(0, maxc-size)]); trunc=True; break
    out.append(part); size+=len(part)+2
print("PDF 共 %d 页，已读取第 %d-%d 页（按文本层提取，扫描件可能没有文字）：" % (total, start, min(end, total)))
print("\n\n".join(out))
if trunc:
    print("\n[内容已截断，请用 start_page/end_page 分段读取]")
`

// astraAgentReadPDFTool 读取工作区 PDF 文本（对标 ZCode read-pdf）。解析在无网络独立沙箱里执行，只读工作区文件。
func astraAgentReadPDFTool(ctx context.Context, taskId int, work string, step int, inputStr string) (string, error) {
	args, raw := astraAgentWorkspaceArgs(inputStr)
	rel := astraAgentArgString(args, raw, "path", "file", "filename")
	if rel == "" {
		return "", fmt.Errorf("read_pdf 需要 path 参数（工作区内的 PDF 相对路径）")
	}
	startPage := astraAgentArgInt(args, 1, 1, 100000, "start_page", "start", "page")
	endPage := astraAgentArgInt(args, 0, 0, 100000, "end_page", "end")
	maxChars := astraAgentArgInt(args, 8000, 500, 20000, "max_chars", "max_length")
	// 先走安全路径校验，拒绝符号链接、越界路径和超大文件。
	if _, ok, err := astraAgentReadWorkspaceRegular(work, rel); err != nil {
		return "", err
	} else if !ok {
		return "", fmt.Errorf("文件不存在：%s", rel)
	}
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	rel = strings.TrimPrefix(rel, "./")
	return astraAgentRunPDFExtract(ctx, work, rel, startPage, endPage, maxChars)
}

func astraAgentRunPDFExtract(ctx context.Context, work, rel string, startPage, endPage, maxChars int) (string, error) {
	if err := astraAgentPrepareSandboxWork(work); err != nil {
		return "", err
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", err
	}
	// 确保沙箱低权限用户能读取该 PDF（工作区文件本来就属于 astraagent，修正历史遗留的 root 属主）。
	full, err := astraAgentWorkspaceSafePath(work, rel)
	if err != nil {
		return "", err
	}
	if fi, e := os.Lstat(full); e == nil && fi.Mode().IsRegular() && fi.Mode()&os.ModeSymlink == 0 {
		_ = astraAgentChown(full, uid, gid)
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	props := []string{
		"--wait", "--collect", "--pipe", "--quiet",
		"--property=User=" + astraAgentSandboxUserName(),
		"--property=Group=" + astraAgentSandboxUserName(),
		"--property=PrivateNetwork=yes",
		"--property=PrivateDevices=yes",
		"--property=PrivateTmp=yes",
		"--property=NoNewPrivileges=yes",
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=yes",
		"--property=ProtectKernelTunables=yes",
		"--property=ProtectKernelModules=yes",
		"--property=ProtectControlGroups=yes",
		"--property=ProtectClock=yes",
		"--property=RestrictSUIDSGID=yes",
		"--property=RestrictRealtime=yes",
		"--property=LockPersonality=yes",
		"--property=RestrictNamespaces=yes",
		"--property=CapabilityBoundingSet=",
		"--property=ReadWritePaths=" + work,
		"--property=WorkingDirectory=" + work,
		"--property=MemoryMax=512M",
		"--property=MemorySwapMax=0",
		"--property=CPUQuota=100%",
		"--property=TasksMax=64",
		"--property=RuntimeMaxSec=55",
		"--setenv=PATH=/usr/local/bin:/usr/bin:/bin",
		"--setenv=LC_ALL=C.UTF-8",
		"--setenv=LANG=C.UTF-8",
		"--setenv=HOME=" + work,
		"--setenv=TMPDIR=" + work,
		"--setenv=PYTHONIOENCODING=utf-8",
	}
	pdfArgs := []string{"/usr/bin/python3", "-I", "-c", astraAgentPDFExtractCode, rel, fmt.Sprintf("%d", startPage), fmt.Sprintf("%d", endPage), fmt.Sprintf("%d", maxChars)}
	exe, cmdArgs, cleanupID, werr := astraAgentSandboxExecCommand(work, 55, "", props, pdfArgs)
	if werr != nil {
		return "", werr
	}
	if cleanupID != "" {
		defer astraAgentDockerStopContainer(cleanupID)
	}
	cmd := exec.CommandContext(cctx, exe, cmdArgs...)
	cmd.Dir = work
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	runErr := cmd.Run()
	out := strings.TrimSpace(buf.String())
	if cctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("PDF 解析超时（55 秒），请减少页数或拆分文件")
	}
	if runErr != nil && out == "" {
		return "", fmt.Errorf("PDF 解析失败：%v", runErr)
	}
	if !utf8.ValidString(out) {
		out = strings.ToValidUTF8(out, "")
	}
	if out == "" {
		return "（PDF 没有提取到文本，可能是扫描件）", nil
	}
	return astraTruncate(out, 16000), nil
}
