package common

import "os"

// AgentEnv 读取 Agent 配置环境变量（统一入口，便于集中管理键名）。
func AgentEnv(key string) string {
	return os.Getenv(key)
}
