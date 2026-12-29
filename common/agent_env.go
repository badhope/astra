package common

import (
	"os"
	"strings"
)

// AgentEnvName 把旧的 XJ_AGENT_* / XJ_* 配置键映射到新的 ASTRA_AGENT_* / ASTRA_* 名字。
// 其他键原样返回。
func AgentEnvName(key string) string {
	switch {
	case strings.HasPrefix(key, "XJ_AGENT_"):
		return "ASTRA_AGENT_" + strings.TrimPrefix(key, "XJ_AGENT_")
	case strings.HasPrefix(key, "XJ_"):
		return "ASTRA_" + strings.TrimPrefix(key, "XJ_")
	default:
		return key
	}
}

// AgentEnv 读取 Agent 配置环境变量：优先新名字 ASTRA_AGENT_*，未设置时回退旧名字 XJ_AGENT_*。
// 传完整旧键名（例如 "XJ_AGENT_WORKER_ONLY"）即可，非 XJ_ 前缀的键等同 os.Getenv。
func AgentEnv(key string) string {
	if newKey := AgentEnvName(key); newKey != key {
		if v := os.Getenv(newKey); v != "" {
			return v
		}
	}
	return os.Getenv(key)
}
