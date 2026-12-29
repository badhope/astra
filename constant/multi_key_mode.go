package constant

type MultiKeyMode string

const (
	MultiKeyModeRandom   MultiKeyMode = "random"   // 随机
	MultiKeyModePolling  MultiKeyMode = "polling"  // 轮询
	MultiKeyModeWeighted MultiKeyMode = "weighted" // 按权重随机（未配置权重时等同随机）
)
