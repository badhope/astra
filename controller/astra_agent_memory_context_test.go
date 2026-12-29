package controller

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/badhope/astra/model"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openMemoryContextTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	require.NoError(t, db.AutoMigrate(&model.AstraUserMemory{}, &model.AstraAgentProject{}))
	return db
}

func TestAstraAgentSelectUserMemoriesRanksRelevantAndDedupesProject(t *testing.T) {
	db := openMemoryContextTestDB(t)
	project := &model.AstraAgentProject{UserId: 7, Name: "demo", Memory: "使用 bun 运行前端检查"}
	require.NoError(t, db.Create(project).Error)

	seeds := []*model.AstraUserMemory{
		{UserId: 7, Content: "部署前先运行 go test ./controller 验证后端"},
		{UserId: 7, Content: "使用 bun 运行前端检查"},
		{UserId: 7, Content: "喜欢深色主题"},
		{UserId: 7, Content: "周末提醒我买咖啡"},
	}
	for _, m := range seeds {
		require.NoError(t, db.Create(m).Error)
	}

	got := astraAgentSelectUserMemories(7, project.Id, "帮我运行 go test ./controller 验证后端", 2000)
	require.NotEmpty(t, got)
	require.Contains(t, got[0], "go test ./controller")
	for _, line := range got {
		require.NotContains(t, line, "使用 bun 运行前端检查", "项目长期记忆已有约定不应在用户记忆中重复注入")
	}

	// 小预算下按相关性优先截断，不因为无关的新记忆挤掉任务相关记忆。
	limited := astraAgentSelectUserMemories(7, 0, "go test ./controller", 60)
	require.NotEmpty(t, limited)
	require.Contains(t, limited[0], "go test ./controller")
	total := 0
	for _, line := range limited {
		total += utf8.RuneCountInString(line)
	}
	require.LessOrEqual(t, total, 60)
}

func TestAstraAgentMemoryTermsExtractsEnglishAndChineseBigrams(t *testing.T) {
	terms := astraAgentMemoryTerms("运行 go test ./controller 验证登录")
	joined := strings.Join(terms, "|")
	for _, want := range []string{"go", "test", "controller", "运行", "验证", "登录"} {
		require.Contains(t, joined, want)
	}
	require.NotContains(t, joined, " ")
}
