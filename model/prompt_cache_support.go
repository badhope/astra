package model

import (
	"slices"
	"sync"
	"time"
)

type promptCacheSupportEntry struct {
	supported bool
	expires   time.Time
}

var promptCacheSupportState = struct {
	sync.RWMutex
	entries map[string]promptCacheSupportEntry
}{entries: make(map[string]promptCacheSupportEntry)}

// ModelSupportsPromptCache 报告模型目录元数据是否声明支持提示缓存（caching 能力或 cache_min_tokens）。
// 结果在内存中缓存 5 分钟，避免每次请求都查库。
func ModelSupportsPromptCache(modelName string) bool {
	if modelName == "" {
		return false
	}
	now := time.Now()
	promptCacheSupportState.RLock()
	entry, ok := promptCacheSupportState.entries[modelName]
	promptCacheSupportState.RUnlock()
	if ok && now.Before(entry.expires) {
		return entry.supported
	}
	supported := false
	if DB != nil {
		var row struct {
			Capabilities   string
			CacheMinTokens int
		}
		err := DB.Model(&Model{}).
			Select("capabilities", "cache_min_tokens").
			Where("model_name = ?", modelName).
			Limit(1).
			Scan(&row).Error
		if err == nil {
			supported = row.CacheMinTokens > 0 || slices.Contains(parseModelMetaList(row.Capabilities), "caching")
		}
	}
	promptCacheSupportState.Lock()
	promptCacheSupportState.entries[modelName] = promptCacheSupportEntry{supported: supported, expires: now.Add(5 * time.Minute)}
	promptCacheSupportState.Unlock()
	return supported
}

// ResetPromptCacheSupportCacheForTest 清空提示缓存支持查询缓存（测试用）。
func ResetPromptCacheSupportCacheForTest() {
	promptCacheSupportState.Lock()
	promptCacheSupportState.entries = make(map[string]promptCacheSupportEntry)
	promptCacheSupportState.Unlock()
}
