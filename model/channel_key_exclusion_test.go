package model

import (
	"testing"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/constant"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetNextEnabledKeyExcluding(t *testing.T) {
	for _, tc := range []struct {
		name     string
		excluded map[int]bool
		wantKey  string
		wantIdx  int
	}{
		{name: "no exclusion follows polling", excluded: nil, wantKey: "k0", wantIdx: 0},
		{name: "skip failed key", excluded: map[int]bool{0: true}, wantKey: "k1", wantIdx: 1},
		{name: "skip two failed keys", excluded: map[int]bool{0: true, 1: true}, wantKey: "k2", wantIdx: 2},
		{name: "all excluded falls back to normal selection", excluded: map[int]bool{0: true, 1: true, 2: true}, wantKey: "k0", wantIdx: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useScheduledChannelDatabase(t)
			autoBan := 1
			channel := &Channel{
				Type: constant.ChannelTypeOpenAI, Name: "multi-key-exclusion", Key: "k0\nk1\nk2",
				Status: common.ChannelStatusEnabled, Models: "m", Group: "default", AutoBan: &autoBan,
				ChannelInfo: ChannelInfo{
					IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModePolling,
					MultiKeyPollingIndex: 0, MultiKeyStatusList: map[int]int{},
				},
			}
			require.NoError(t, channel.Insert())
			InitChannelCache()
			key, idx, apiErr := channel.GetNextEnabledKeyExcluding(tc.excluded)
			require.Nil(t, apiErr)
			assert.Equal(t, tc.wantKey, key)
			assert.Equal(t, tc.wantIdx, idx)
		})
	}
}

func TestPickWeightedKeyIndexAtDeterministic(t *testing.T) {
	candidates := []int{0, 1, 2}
	weights := map[int]int{0: 3, 1: 1, 2: 0}
	// 权重按 <=0 记 1 计算：0->3, 1->1, 2->1，总权重 5。
	assert.Equal(t, 0, pickWeightedKeyIndexAt(candidates, weights, 0))
	assert.Equal(t, 0, pickWeightedKeyIndexAt(candidates, weights, 2))
	assert.Equal(t, 1, pickWeightedKeyIndexAt(candidates, weights, 3))
	assert.Equal(t, 2, pickWeightedKeyIndexAt(candidates, weights, 4))
	assert.Equal(t, -1, pickWeightedKeyIndexAt(nil, weights, 0))
}

func TestWeightedMultiKeyModeExcludesFailedKey(t *testing.T) {
	useScheduledChannelDatabase(t)
	autoBan := 1
	channel := &Channel{
		Type: constant.ChannelTypeOpenAI, Name: "multi-key-weighted", Key: "k0\nk1\nk2",
		Status: common.ChannelStatusEnabled, Models: "m", Group: "default", AutoBan: &autoBan,
		ChannelInfo: ChannelInfo{
			IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModeWeighted,
			MultiKeyStatusList: map[int]int{}, MultiKeyWeights: map[int]int{0: 1000, 1: 1, 2: 1},
		},
	}
	require.NoError(t, channel.Insert())
	InitChannelCache()
	key, idx, apiErr := channel.GetNextEnabledKeyExcluding(map[int]bool{0: true})
	require.Nil(t, apiErr)
	assert.Contains(t, []int{1, 2}, idx, "failed heaviest key is excluded")
	if idx == 1 {
		assert.Equal(t, "k1", key)
	} else {
		assert.Equal(t, "k2", key)
	}
}

func TestSessionKeyAffinitySelectionIsStable(t *testing.T) {
	channel := &Channel{Id: 42, ChannelInfo: ChannelInfo{MultiKeyMode: constant.MultiKeyModeRandom}}
	candidates := []int{0, 1, 2, 3}
	first := pickSessionKeyIndex(channel, candidates, "session-abc|model-x")
	for i := 0; i < 10; i++ {
		assert.Equal(t, first, pickSessionKeyIndex(channel, candidates, "session-abc|model-x"))
	}
	weighted := &Channel{Id: 42, ChannelInfo: ChannelInfo{
		MultiKeyMode:    constant.MultiKeyModeWeighted,
		MultiKeyWeights: map[int]int{0: 1, 1: 10, 2: 100, 3: 1},
	}}
	assert.Equal(t, pickSessionKeyIndex(weighted, candidates, "session-abc|model-x"), pickSessionKeyIndex(weighted, candidates, "session-abc|model-x"))
}

func TestSessionAffinityRespectsExcludedKeys(t *testing.T) {
	useScheduledChannelDatabase(t)
	autoBan := 1
	channel := &Channel{
		Type: constant.ChannelTypeOpenAI, Name: "multi-key-session", Key: "k0\nk1\nk2",
		Status: common.ChannelStatusEnabled, Models: "m", Group: "default", AutoBan: &autoBan,
		ChannelInfo: ChannelInfo{
			IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModeRandom,
			MultiKeyStatusList: map[int]int{},
		},
	}
	require.NoError(t, channel.Insert())
	InitChannelCache()
	key1, idx1, apiErr := channel.GetNextEnabledKeyForSession(nil, "sess-stable|m")
	require.Nil(t, apiErr)
	key2, idx2, apiErr := channel.GetNextEnabledKeyForSession(nil, "sess-stable|m")
	require.Nil(t, apiErr)
	assert.Equal(t, idx1, idx2)
	assert.Equal(t, key1, key2)

	// 排除原 key 后必须落到另一把 key，不会继续用失败的那把。
	key3, idx3, apiErr := channel.GetNextEnabledKeyForSession(map[int]bool{idx1: true}, "sess-stable|m")
	require.Nil(t, apiErr)
	assert.NotEqual(t, idx1, idx3)
	assert.NotEqual(t, key1, key3)
}

func TestPollingModeIgnoresSessionAffinity(t *testing.T) {
	useScheduledChannelDatabase(t)
	autoBan := 1
	channel := &Channel{
		Type: constant.ChannelTypeOpenAI, Name: "multi-key-poll-session", Key: "k0\nk1\nk2",
		Status: common.ChannelStatusEnabled, Models: "m", Group: "default", AutoBan: &autoBan,
		ChannelInfo: ChannelInfo{
			IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModePolling,
			MultiKeyPollingIndex: 0, MultiKeyStatusList: map[int]int{},
		},
	}
	require.NoError(t, channel.Insert())
	InitChannelCache()
	key, idx, apiErr := channel.GetNextEnabledKeyForSession(nil, "sess-stable|m")
	require.Nil(t, apiErr)
	assert.Equal(t, 0, idx)
	assert.Equal(t, "k0", key)
}
