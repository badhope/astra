package controller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/badhope/astra/model"
)

// astraAgentWorkspacePolicy 是工作区级审批策略（.astra/policy.json）。
// 对标 Cline 的自动批准白名单与 Codex execpolicy：命令白名单/黑名单优先于工具级自动批准。
type astraAgentWorkspacePolicy struct {
	AutoApproveTools []string `json:"auto_approve_tools,omitempty"`
	CommandAllowlist []string `json:"command_allowlist,omitempty"`
	CommandDenylist  []string `json:"command_denylist,omitempty"`
}

// astraAgentLoadWorkspacePolicy 读取工作区策略；文件不存在或非法时返回空策略（fail-closed：仍逐次审批）。
func astraAgentLoadWorkspacePolicy(workspaceDir string) astraAgentWorkspacePolicy {
	var p astraAgentWorkspacePolicy
	if strings.TrimSpace(workspaceDir) == "" {
		return p
	}
	path := filepath.Join(workspaceDir, ".astra", "policy.json")
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() > 256*1024 {
		return p
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	if json.Unmarshal(data, &p) != nil {
		return astraAgentWorkspacePolicy{}
	}
	return p
}

func astraAgentPolicyCommand(inputStr string) string {
	var a struct {
		Command string `json:"command"`
	}
	if json.Unmarshal([]byte(inputStr), &a) == nil && strings.TrimSpace(a.Command) != "" {
		return a.Command
	}
	if args, raw := astraAgentWorkspaceArgs(inputStr); args != nil {
		if cmd := strings.TrimSpace(astraAgentArgString(args, raw, "command")); cmd != "" {
			return cmd
		}
	}
	return strings.TrimSpace(inputStr)
}

func astraAgentPolicyRegexMatch(patterns []string, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	for _, pat := range patterns {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			continue
		}
		if re.MatchString(text) {
			return true
		}
	}
	return false
}

// evaluate 返回 (autoApproved, denied)。deny 规则优先且始终不能自动放行；显式 deny 仍由审批兜底拦截。
func (p astraAgentWorkspacePolicy) evaluate(tool, inputStr string) (bool, bool) {
	tool = strings.ToLower(strings.TrimSpace(tool))
	if tool == "run_command" {
		cmd := astraAgentPolicyCommand(inputStr)
		if astraAgentPolicyRegexMatch(p.CommandDenylist, cmd) {
			return false, true
		}
		if astraAgentPolicyRegexMatch(p.CommandAllowlist, cmd) {
			return true, false
		}
		return false, false
	}
	for _, t := range p.AutoApproveTools {
		if strings.EqualFold(strings.TrimSpace(t), tool) {
			return true, false
		}
	}
	return false, false
}

// astraAgentCallNeedsApproval 统一判断一次 guarded 工具调用是否需要人工审批。
func astraAgentCallNeedsApproval(mode, workspaceDir string, task *model.AstraAgentTask, tool, inputStr string) bool {
	if !astraAgentModeRequiresApproval(mode, tool) {
		return false
	}
	policy := astraAgentLoadWorkspacePolicy(workspaceDir)
	autoApproved, denied := policy.evaluate(tool, inputStr)
	if denied {
		return true
	}
	if autoApproved {
		return false
	}
	return !astraAgentTaskToolGrantedForCall(task, tool, inputStr)
}
