package controller

import (
	"encoding/json"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunCommandGrantIsScopedToExactCommand(t *testing.T) {
	cmdA := `{"command":"go test ./model"}`
	cmdB := `{"command":"rm -rf /tmp/anything"}`
	scope := astraAgentCommandGrantScope(cmdA)
	require.NotEmpty(t, scope)

	grants, _ := json.Marshal([]string{scope})
	task := &model.AstraAgentTask{GrantedToolsJson: string(grants)}
	assert.True(t, astraAgentTaskToolGrantedForCall(task, "run_command", cmdA))
	assert.False(t, astraAgentTaskToolGrantedForCall(task, "run_command", cmdB))

	// 历史数据里按工具名保存的 run_command 不再整类放行
	legacy, _ := json.Marshal([]string{"run_command"})
	legacyTask := &model.AstraAgentTask{GrantedToolsJson: string(legacy)}
	assert.False(t, astraAgentTaskToolGrantedForCall(legacyTask, "run_command", cmdA))

	// 其它工具仍按名称记住
	writeGrants, _ := json.Marshal([]string{"write_file"})
	writeTask := &model.AstraAgentTask{GrantedToolsJson: string(writeGrants)}
	assert.True(t, astraAgentTaskToolGrantedForCall(writeTask, "write_file", `{"path":"a.txt"}`))
}
