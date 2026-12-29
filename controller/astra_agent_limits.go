package controller

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// astraAgent 资源分配策略（全部可用环境变量覆盖，非法值回退默认值）。
//
// 默认按宿主机 CPU / 内存自动估算总并发：当前生产为 2 vCPU / 3.8GB，
// 每个任务按 512MB 沙箱 + 浏览器/子 Agent/进程自身开销约 1.5GB 预算，
// 因此默认总并发为 2，避免 3 个任务叠加子 Agent 把 4GB 机器打满。
func astraAgentEnvIntInRange(name string, def, min, max int) int {
	raw := strings.TrimSpace(common.AgentEnv(name))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < min || v > max {
		return def
	}
	return v
}

func astraAgentHostMemoryGB() float64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		kb, err := strconv.ParseFloat(fields[1], 64)
		if err != nil || kb <= 0 {
			return 0
		}
		return kb / 1024 / 1024
	}
	return 0
}

func astraAgentDefaultTotalConcurrency() int {
	cpu := runtime.NumCPU()
	if cpu < 1 {
		cpu = 1
	}
	memGB := astraAgentHostMemoryGB()
	byMem := 2
	if memGB > 0 {
		byMem = int(memGB / 1.5)
		if byMem < 1 {
			byMem = 1
		}
	}
	total := cpu
	if byMem < total {
		total = byMem
	}
	if total < 1 {
		total = 1
	}
	if total > 8 {
		total = 8
	}
	return total
}

// astraAgentTotalConcurrencyLimit 全站同时运行的 Agent 任务上限（付费 + 免费合计）。
// astraAgentWorkerMaxTasks 单个 Worker 进程最多同时执行的任务数（0 表示不限制，兼容旧行为）。
// 配置为正数时由本地/多机自动扩缩容组件按总并发上限增加 Worker 进程，把并发任务分散到多个进程。
func astraAgentWorkerMaxTasks() int {
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_WORKER_MAX_TASKS"))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0
	}
	if n > 16 {
		n = 16
	}
	return n
}

// 优先级：管理台资源策略 > 环境变量 ASTRA_AGENT_TOTAL_CONCURRENCY > 宿主机自动估算。
func astraAgentTotalConcurrencyLimit() int {
	policy := model.GetAstraAgentResourcePolicy()
	if policy.TotalConcurrency > 0 {
		v := policy.TotalConcurrency
		if v > 16 {
			v = 16
		}
		return v
	}
	return astraAgentEnvIntInRange("ASTRA_AGENT_TOTAL_CONCURRENCY", astraAgentDefaultTotalConcurrency(), 1, 16)
}

// astraAgentPaidConcurrencyLimit 付费/BYOK 任务可占用的运行槽位上限。
func astraAgentPaidConcurrencyLimit() int {
	total := astraAgentTotalConcurrencyLimit()
	policy := model.GetAstraAgentResourcePolicy()
	if policy.PaidConcurrency > 0 {
		v := policy.PaidConcurrency
		if v > total {
			v = total
		}
		if v < 1 {
			v = 1
		}
		return v
	}
	return astraAgentEnvIntInRange("ASTRA_AGENT_PAID_CONCURRENCY", total, 1, total)
}

// astraAgentFreeConcurrencyLimit 免费任务可占用的运行槽位上限（为付费任务预留其余槽位）。
func astraAgentFreeConcurrencyLimit() int {
	total := astraAgentTotalConcurrencyLimit()
	policy := model.GetAstraAgentResourcePolicy()
	if policy.FreeConcurrency > 0 {
		v := policy.FreeConcurrency
		if v > total {
			v = total
		}
		if v < 1 {
			v = 1
		}
		return v
	}
	def := total / 2
	if def < 1 {
		def = 1
	}
	return astraAgentEnvIntInRange("ASTRA_AGENT_FREE_CONCURRENCY", def, 1, total)
}

// astraAgentWorkerRetentionSeconds 失联 Worker 记录的保留时间（默认 5 分钟）；超过即清理，避免旧记录持续触发告警。
func astraAgentWorkerRetentionSeconds() int64 {
	return int64(astraAgentEnvIntInRange("ASTRA_AGENT_WORKER_RETENTION_SECONDS", 300, 60, 86400))
}
