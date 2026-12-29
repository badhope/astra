package common

import (
	"strconv"
)

// 注：下面三个读取函数统一走 AgentEnv，XJ_AGENT_* 这类旧键会自动优先读对应的 ASTRA_AGENT_* 新键。

func GetEnvOrDefault(env string, defaultValue int) int {
	if env == "" {
		return defaultValue
	}
	raw := AgentEnv(env)
	if raw == "" {
		return defaultValue
	}
	num, err := strconv.Atoi(raw)
	if err != nil {
		SysError(LogText("failed to parse %s: %s, using default value: %d", env, err.Error(), defaultValue))
		return defaultValue
	}
	return num
}

func GetEnvOrDefaultString(env string, defaultValue string) string {
	if env == "" {
		return defaultValue
	}
	if raw := AgentEnv(env); raw != "" {
		return raw
	}
	return defaultValue
}

func GetEnvOrDefaultBool(env string, defaultValue bool) bool {
	if env == "" {
		return defaultValue
	}
	raw := AgentEnv(env)
	if raw == "" {
		return defaultValue
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		SysError(LogText("failed to parse %s: %s, using default value: %t", env, err.Error(), defaultValue))
		return defaultValue
	}
	return b
}
