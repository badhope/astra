package controller

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// astraAgentGoalPrompt 把 Goal 目标与验收标准注入系统提示，要求模型在 finish 前必须实际验证。
func astraAgentGoalPrompt(task *model.AstraAgentTask) string {
	if task == nil || !task.GoalMode {
		return ""
	}
	goal := strings.TrimSpace(task.Goal)
	if goal == "" {
		goal = task.Prompt
	}
	criteria := strings.TrimSpace(task.AcceptanceCriteria)
	if criteria == "" {
		criteria = "未单独提供验收标准：请根据目标自行列出可核验的完成条件（例如测试通过、构建成功、文件/页面/数据实际检查结果），并逐项给出证据。"
	}
	var b strings.Builder
	b.WriteString("\n\n【Goal 目标模式（最高优先级约束）】\n")
	b.WriteString("目标：\n")
	b.WriteString(astraTruncate(goal, 4000))
	b.WriteString("\n\n验收标准：\n")
	b.WriteString(astraTruncate(criteria, 4000))
	b.WriteString("\n\n执行要求：\n")
	b.WriteString("1. 不要只口头声称完成；必须实际调用工具检查、运行测试/构建/命令或读取文件/页面来验证。\n")
	b.WriteString("2. 修改代码或配置后调用 diagnostics 检查语法/JSON 错误，结合测试实际验证；准备 finish 前必须调用 verify_goal，提交每一项验收检查的 passed 与 evidence（实际命令输出、文件路径或观察结果）。\n")
	b.WriteString("3. 任一验收项未通过时 verify_goal 必须传 passed=false，并继续修复问题，修复后重新验证。\n")
	b.WriteString("4. 只有 verify_goal 返回通过后，才能调用 finish 给出最终答复；最终答复中说明验证命令与结果。\n")
	return b.String()
}

type astraAgentGoalCheck struct {
	Criterion string `json:"criterion"`
	Passed    bool   `json:"passed"`
	Evidence  string `json:"evidence"`
}

type astraAgentGoalSubmission struct {
	Passed  bool                  `json:"passed"`
	Summary string                `json:"summary"`
	Checks  []astraAgentGoalCheck `json:"checks"`
}

// astraAgentVerifyGoalSubmission 校验并持久化 Goal 验收结果；必须提供至少一项带证据的检查。
func astraAgentVerifyGoalSubmission(taskId int, workerId, inputStr string) (string, bool, error) {
	var sub astraAgentGoalSubmission
	if err := json.Unmarshal([]byte(strings.TrimSpace(inputStr)), &sub); err != nil {
		return "", false, fmt.Errorf("verify_goal 参数必须是 JSON，例如 {\"passed\":true,\"summary\":\"...\",\"checks\":[{\"criterion\":\"测试通过\",\"passed\":true,\"evidence\":\"go test ./... 通过\"}]}")
	}
	if len(sub.Checks) == 0 {
		return "", false, fmt.Errorf("verify_goal 至少需要 1 项验收检查（checks），并填写 criterion 与 evidence")
	}
	if len(sub.Checks) > 30 {
		return "", false, fmt.Errorf("verify_goal 的 checks 最多 30 项")
	}
	allPassed := true
	var lines []string
	for i := range sub.Checks {
		chk := &sub.Checks[i]
		chk.Criterion = astraTruncate(strings.TrimSpace(chk.Criterion), 500)
		chk.Evidence = astraTruncate(strings.TrimSpace(chk.Evidence), 800)
		if chk.Criterion == "" {
			return "", false, fmt.Errorf("verify_goal 第 %d 项缺少 criterion", i+1)
		}
		if strings.TrimSpace(chk.Evidence) == "" {
			return "", false, fmt.Errorf("verify_goal 第 %d 项缺少 evidence：必须填写实际验证证据，不能空口声明通过", i+1)
		}
		if !chk.Passed {
			allPassed = false
		}
		mark := "未通过"
		if chk.Passed {
			mark = "通过"
		}
		lines = append(lines, fmt.Sprintf("- [%s] %s：%s", mark, chk.Criterion, chk.Evidence))
	}
	// 任一项未通过时，整体不能宣称通过。
	passed := sub.Passed && allPassed
	sub.Summary = astraTruncate(strings.TrimSpace(sub.Summary), 2000)
	now := common.GetTimestamp()
	sub.Passed = passed
	raw, _ := json.Marshal(map[string]any{
		"passed": passed, "summary": sub.Summary, "checks": sub.Checks, "verified_at": now,
	})
	status := "failed"
	if passed {
		status = "passed"
	}
	if err := model.UpdateAstraAgentTaskGoal(taskId, workerId, status, string(raw)); err != nil {
		return "", false, fmt.Errorf("保存验收结果失败：%v", err)
	}
	astraTraceEvent(taskId, "goal_verified", map[string]any{
		"passed": passed, "checks": len(sub.Checks), "summary": sub.Summary,
	}, 0)
	var out strings.Builder
	if passed {
		out.WriteString(fmt.Sprintf("Goal 验收已通过（共 %d 项检查，已记录证据）。现在可以调用 finish 提交最终答复。\n", len(sub.Checks)))
	} else {
		out.WriteString("Goal 验收未通过。请不要结束任务：继续修复未通过项，完成后重新调用 verify_goal。\n")
	}
	out.WriteString(strings.Join(lines, "\n"))
	if sub.Summary != "" {
		out.WriteString("\n摘要：" + sub.Summary)
	}
	return out.String(), passed, nil
}

// 保持 time 引用避免未来扩展验收时间字段时重复引入。
var _ = time.Now
