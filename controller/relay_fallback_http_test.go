package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/constant"
	"github.com/badhope/astra/middleware"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/relaykit/types"
	"github.com/badhope/astra/service"
	"github.com/badhope/astra/setting"
	"github.com/badhope/astra/setting/ratio_setting"
	"github.com/badhope/astra/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func setupRelayFallbackHTTPTest(t *testing.T) (*model.User, *model.Token) {
	t.Helper()
	previousDB := model.DB
	previousLogDB := model.LOG_DB
	previousType := common.MainDatabaseType()
	previousLogType := common.LogDatabaseType()
	previousRedis := common.RedisEnabled
	previousRDB := common.RDB
	previousMaster, previousMemory, previousSQLite := common.IsMasterNode, common.MemoryCacheEnabled, common.SQLitePath
	previousEnabled := setting.ModelRequestRateLimitEnabled
	previousBatch, previousLogs, previousCount := common.BatchUpdateEnabled, common.LogConsumeEnabled, constant.CountToken
	fetchSettings := system_setting.GetFetchSetting()
	previousFetchSettings := *fetchSettings
	fetchSettings.AllowPrivateIp = true
	fetchSettings.AllowedPorts = []string{"1-65535"}

	t.Setenv("SQL_DSN", "")
	t.Setenv("LOG_SQL_DSN", "")
	common.IsMasterNode, common.MemoryCacheEnabled, common.RedisEnabled = false, false, false
	common.SQLitePath = filepath.Join(t.TempDir(), "fallback-http.db")
	require.NoError(t, model.InitDB())
	db := model.DB
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, model.InitLogDB())
	logDB := model.LOG_DB
	if logDB != db {
		logSQL, err := logDB.DB()
		require.NoError(t, err)
		logSQL.SetMaxOpenConns(1)
		t.Cleanup(func() { require.NoError(t, logSQL.Close()) })
	}
	common.BatchUpdateEnabled, common.LogConsumeEnabled, constant.CountToken = false, true, false
	setting.ModelRequestRateLimitEnabled = false
	service.InitHttpClient()
	t.Cleanup(func() {
		model.DB = previousDB
		model.LOG_DB = previousLogDB
		common.SetDatabaseTypes(previousType, previousLogType)
		common.RedisEnabled = previousRedis
		common.RDB = previousRDB
		common.IsMasterNode, common.MemoryCacheEnabled, common.SQLitePath = previousMaster, previousMemory, previousSQLite
		common.BatchUpdateEnabled, common.LogConsumeEnabled, constant.CountToken = previousBatch, previousLogs, previousCount
		setting.ModelRequestRateLimitEnabled = previousEnabled
		*fetchSettings = previousFetchSettings
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Ability{}, &model.Log{}, &model.Option{}))
	oldModelRatio, oldCompletionRatio, oldGroupRatio := ratio_setting.ModelRatio2JSONString(), ratio_setting.CompletionRatio2JSONString(), ratio_setting.GroupRatio2JSONString()
	t.Cleanup(func() {
		_ = ratio_setting.UpdateModelRatioByJSONString(oldModelRatio)
		_ = ratio_setting.UpdateCompletionRatioByJSONString(oldCompletionRatio)
		_ = ratio_setting.UpdateGroupRatioByJSONString(oldGroupRatio)
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-4o":1.25,"gpt-4o-mini":0.15}`))
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"gpt-4o":1,"gpt-4o-mini":1}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1}`))
	user := &model.User{Id: 6077001, Username: "fallback-http-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100000, AuthVersion: 1, Setting: `{"billing_preference":"wallet_only"}`}
	require.NoError(t, db.Create(user).Error)
	token := &model.Token{UserId: user.Id, Key: "fallbackhttptoken", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 100000}
	require.NoError(t, db.Create(token).Error)
	return user, token
}

func TestRelayHTTPFallbackAcrossModelsBillsServingModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	user, token := setupRelayFallbackHTTPTest(t)
	var mu sync.Mutex
	var seenModels []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(raw, &req)
		mu.Lock()
		seenModels = append(seenModels, req.Model)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if req.Model != "gpt-4o-mini" {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"primary upstream failed","type":"server_error"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-fallback", "object": "chat.completion", "created": 1735689600, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "ok from fallback"}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 5, "completion_tokens": 2, "total_tokens": 7},
		})
	}))
	defer upstream.Close()

	channel := &model.Channel{
		Name: "fallback-http-upstream", Key: "sk-upstream", Status: common.ChannelStatusEnabled,
		Type: constant.ChannelTypeOpenAI, Group: "default", Models: "gpt-4o,gpt-4o-mini", BaseURL: &upstream.URL,
	}
	require.NoError(t, model.DB.Create(channel).Error)
	for _, modelName := range []string{"gpt-4o", "gpt-4o-mini"} {
		require.NoError(t, model.DB.Create(&model.Ability{ChannelId: channel.Id, Model: modelName, Group: "default", Enabled: true}).Error)
	}

	engine := gin.New()
	engine.POST("/v1/chat/completions", middleware.TokenAuth(), middleware.Distribute(), func(c *gin.Context) {
		Relay(c, types.RelayFormatOpenAI)
	})
	gateway := httptest.NewServer(engine)
	defer gateway.Close()

	req, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/chat/completions", strings.NewReader(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer sk-"+token.Key)
	req.Header.Set("X-Astra-Fallback-Models", "gpt-4o-mini")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	require.Contains(t, string(body), "ok from fallback")
	require.Equal(t, "gpt-4o-mini", resp.Header.Get(service.HeaderFallbackUsed))

	mu.Lock()
	gotModels := append([]string(nil), seenModels...)
	mu.Unlock()
	require.GreaterOrEqual(t, len(gotModels), 2, "must try primary then fallback, got %v", gotModels)
	require.Equal(t, "gpt-4o", gotModels[0])
	require.Equal(t, "gpt-4o-mini", gotModels[len(gotModels)-1])
	for _, m := range gotModels[:len(gotModels)-1] {
		require.Equal(t, "gpt-4o", m, "primary retries must use primary model, got %v", gotModels)
	}

	var consumed int64
	require.Eventually(t, func() bool {
		consumed = 0
		_ = model.LOG_DB.Model(&model.Log{}).Where("token_id = ? AND type = ?", token.Id, model.LogTypeConsume).Count(&consumed).Error
		return consumed == 1
	}, 3*time.Second, 20*time.Millisecond, "fallback success must settle exactly once")
	var logRow model.Log
	require.NoError(t, model.LOG_DB.Where("token_id = ? AND type = ?", token.Id, model.LogTypeConsume).First(&logRow).Error)
	require.Equal(t, "gpt-4o-mini", logRow.ModelName, "settlement log must use the fallback serving model")
	require.NotEmpty(t, logRow.Other, "log should carry billing metadata")

	var refreshed model.User
	require.NoError(t, model.DB.First(&refreshed, user.Id).Error)
	require.Less(t, refreshed.Quota, 100000, "fallback success must charge the user quota")
	var refreshedToken model.Token
	require.NoError(t, model.DB.First(&refreshedToken, token.Id).Error)
	require.Less(t, refreshedToken.RemainQuota, 100000, "token quota must be settled")

}
