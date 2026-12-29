package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// cmdResume 对失败或已停止且工作区仍保留的任务执行断点续跑。
func cmdResume(args []string) error {
	jsonOut := false
	timeoutSec := 900
	extraSteps := 10
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--json" || a == "-json":
			jsonOut = true
		case a == "--timeout" || a == "-timeout" || strings.HasPrefix(a, "--timeout="):
			v := ""
			if strings.HasPrefix(a, "--timeout=") {
				v = strings.TrimPrefix(a, "--timeout=")
			} else if i+1 < len(args) {
				i++
				v = args[i]
			}
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 10 || n > 86400 {
				return errors.New("--timeout 需为 10 到 86400 之间的秒数")
			}
			timeoutSec = n
		case a == "--extra-steps" || a == "-extra-steps" || strings.HasPrefix(a, "--extra-steps="):
			v := ""
			if strings.HasPrefix(a, "--extra-steps=") {
				v = strings.TrimPrefix(a, "--extra-steps=")
			} else if i+1 < len(args) {
				i++
				v = args[i]
			}
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 1 || n > 30 {
				return errors.New("--extra-steps 需为 1 到 30 之间的整数")
			}
			extraSteps = n
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("未知参数：%s", a)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 1 {
		return errors.New("用法：astra-agent resume <任务ID> [--extra-steps 10] [--timeout 900] [--json]")
	}
	id, err := strconv.Atoi(pos[0])
	if err != nil || id <= 0 {
		return errors.New("任务 ID 无效")
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	var task cliTask
	if err := apiRequest(cfg, http.MethodPost, fmt.Sprintf("%s/%d/resume", tasksBasePath(cfg), id), map[string]any{"extra_steps": extraSteps}, &task); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "已续跑任务 #%d：%s\n", task.ID, task.Title)
	code, werr := watchTask(cfg, task.ID, timeoutSec, jsonOut)
	if werr != nil {
		return werr
	}
	if code != 0 {
		return errors.New("任务未成功完成")
	}
	return nil
}
