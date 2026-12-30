package controller

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/stretchr/testify/assert"
)

func TestAstraAgentWorkspacePolicy(t *testing.T) {
	dir := t.TempDir()
	assert.NoError(t, os.MkdirAll(filepath.Join(dir, ".astra"), 0o755))
	policy := `{"auto_approve_tools":["write_file"],"command_allowlist":["^go test "],"command_denylist":["rm -rf","curl .*\\|.*sh"]}`
	assert.NoError(t, os.WriteFile(filepath.Join(dir, ".astra", "policy.json"), []byte(policy), 0o644))
	task := &model.AstraAgentTask{}
	assert.False(t, astraAgentCallNeedsApproval(astraAgentModeGuarded, dir, task, "write_file", `{"name":"a.txt"}`))
	assert.False(t, astraAgentCallNeedsApproval(astraAgentModeGuarded, dir, task, "run_command", `{"command":"go test ./model"}`))
	assert.True(t, astraAgentCallNeedsApproval(astraAgentModeGuarded, dir, task, "run_command", `{"command":"ls /"}`))
	// deny 优先于 allowlist
	assert.True(t, astraAgentCallNeedsApproval(astraAgentModeGuarded, dir, task, "run_command", `{"command":"go test ./model; rm -rf /tmp/x"}`))
	// build 模式本就不需要审批
	assert.False(t, astraAgentCallNeedsApproval(astraAgentModeBuild, dir, task, "run_command", `{"command":"rm -rf /tmp/x"}`))
	// 没有策略文件时 guarded 仍需审批
	empty := t.TempDir()
	assert.True(t, astraAgentCallNeedsApproval(astraAgentModeGuarded, empty, task, "run_command", `{"command":"go test ./model"}`))
}
