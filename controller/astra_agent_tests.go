package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var astraAgentTestTargetRe = regexp.MustCompile(`^(\./\.\.\.|\./[\w./-]+|[\w./-]+)$`)

func astraAgentTestPathExists(work, rel string) bool {
	// rel 仅用于固定的项目标记文件（go.mod / package.json / pytest.ini / conftest.py），
	// 不接收外部输入，因此直接拼接并检查存在性。
	full := filepath.Join(filepath.Clean(work), rel)
	info, err := os.Stat(full)
	return err == nil && !info.IsDir()
}

func astraAgentTestHasPythonTests(work string) bool {
	found := false
	_ = filepath.WalkDir(work, func(path string, d os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != work && (strings.HasPrefix(name, ".") || astraRepoMapSkipDir(name)) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, "test_") && strings.HasSuffix(name, ".py") {
			found = true
		}
		if name == "pytest.ini" || name == "conftest.py" {
			found = true
		}
		return nil
	})
	return found
}

func astraAgentTestNpmHasTest(work string) bool {
	full := filepath.Join(filepath.Clean(work), "package.json")
	b, err := os.ReadFile(full)
	if err != nil || len(b) > astraAgentMaxReadFileBytes {
		return false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return false
	}
	return strings.TrimSpace(pkg.Scripts["test"]) != ""
}

// astraAgentRunTestsTool 自动识别并运行项目测试。封装 run_command 的沙箱执行与超时约束，
// 让 Agent 用确定性入口验证改动，而不是自造不一致的测试命令。
func astraAgentRunTestsTool(ctx context.Context, taskId int, work string, step int, raw string) (string, []astraAgentArtifact, error) {
	args := map[string]any{}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		_ = json.Unmarshal([]byte(raw), &args)
	}
	framework := strings.ToLower(strings.TrimSpace(astraAgentArgString(args, "", "framework", "type")))
	target := strings.TrimSpace(astraAgentArgString(args, "", "target", "package", "path"))
	if framework == "" {
		framework = "auto"
	}
	if target != "" && !astraAgentTestTargetRe.MatchString(target) {
		return "", nil, fmt.Errorf("测试目标只能是相对路径或 ./...，不能包含空格、分号或命令")
	}
	if framework == "auto" {
		switch {
		case astraAgentTestPathExists(work, "go.mod"):
			framework = "go"
		case astraAgentTestPathExists(work, "package.json") && astraAgentTestNpmHasTest(work):
			framework = "npm"
		case astraAgentTestPathExists(work, "pytest.ini") || astraAgentTestPathExists(work, "conftest.py") || astraAgentTestHasPythonTests(work):
			framework = "pytest"
		default:
			return "未检测到可运行测试的项目：需要 go.mod、带 test 脚本的 package.json 或 Python 测试文件。请先补测试，或用 run_command 指定项目自有测试命令。", nil, nil
		}
	}
	var command, label string
	switch framework {
	case "go":
		if target == "" {
			target = "./..."
		}
		command = "go test -count=1 " + target
		label = "go test " + target
	case "npm":
		command = "npm test --silent"
		label = "npm test"
	case "pytest", "python":
		framework = "pytest"
		command = "python3 -m pytest -q"
		if target != "" {
			command += " " + target
		}
		label = "pytest"
	case "unittest":
		command = "python3 -m unittest discover -v"
		if target != "" {
			command += " -s " + target
		}
		label = "unittest"
	default:
		return "", nil, fmt.Errorf("不支持的 framework：%s（可选 auto / go / npm / pytest / unittest）", framework)
	}
	payload, _ := json.Marshal(map[string]any{"command": command, "timeout_sec": 180})
	out, arts, err := astraAgentRunCommand(ctx, taskId, work, step, string(payload))
	out = strings.TrimSpace(out)
	if err != nil {
		if out != "" {
			return fmt.Sprintf("[run_tests:%s] 测试未通过或执行失败：%v\n%s", label, err, out), arts, nil
		}
		return fmt.Sprintf("[run_tests:%s] 测试未通过或执行失败：%v", label, err), arts, nil
	}
	if out == "" {
		out = "（无输出）"
	}
	return fmt.Sprintf("[run_tests:%s] 测试命令执行完成：\n%s", label, out), arts, nil
}
