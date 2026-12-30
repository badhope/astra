package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelSupportsPromptCache(t *testing.T) {
	resetPricingEndpointTestTables(t)
	ResetPromptCacheSupportCacheForTest()
	t.Cleanup(ResetPromptCacheSupportCacheForTest)
	require.NoError(t, DB.Create(&Model{ModelName: "cache-yes", Status: 1, Capabilities: `["tools","caching"]`}).Error)
	require.NoError(t, DB.Create(&Model{ModelName: "cache-min", Status: 1, CacheMinTokens: 1024}).Error)
	require.NoError(t, DB.Create(&Model{ModelName: "cache-no", Status: 1, Capabilities: `["tools"]`}).Error)

	assert.True(t, ModelSupportsPromptCache("cache-yes"))
	assert.True(t, ModelSupportsPromptCache("cache-min"))
	assert.False(t, ModelSupportsPromptCache("cache-no"))
	assert.False(t, ModelSupportsPromptCache("missing"))
	assert.False(t, ModelSupportsPromptCache(""))
}
