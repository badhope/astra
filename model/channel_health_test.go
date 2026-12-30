package model

import (
	"testing"

	"github.com/badhope/astra/constant"
	"github.com/badhope/astra/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelHealthDecayRecoverAndFloor(t *testing.T) {
	ResetChannelHealthForTest()
	t.Cleanup(ResetChannelHealthForTest)

	assert.Equal(t, float64(1), ChannelHealthScore(1))
	RecordChannelFailure(1)
	assert.InDelta(t, 0.5, ChannelHealthScore(1), 0.001)
	assert.Equal(t, 1, ChannelFailureStreak(1))
	RecordChannelFailure(1)
	assert.Equal(t, 2, ChannelFailureStreak(1))
	for i := 0; i < 10; i++ {
		RecordChannelFailure(1)
	}
	assert.InDelta(t, healthMinScore, ChannelHealthScore(1), 0.001, "health never drops below floor")

	RecordChannelSuccess(1)
	assert.Equal(t, 0, ChannelFailureStreak(1))
	assert.Greater(t, ChannelHealthScore(1), healthMinScore)
	for i := 0; i < 60; i++ {
		RecordChannelSuccess(1)
	}
	assert.Equal(t, float64(1), ChannelHealthScore(1), "fully recovered state is cleaned")
}

func TestEffectiveChannelWeightUsesHealth(t *testing.T) {
	ResetChannelHealthForTest()
	t.Cleanup(ResetChannelHealthForTest)
	weight := uint(100)
	channel := &Channel{Id: 9}
	channel.Weight = &weight
	assert.Equal(t, 100, effectiveChannelWeightValue(channel))

	RecordChannelFailure(9) // 0.5
	assert.Equal(t, 50, effectiveChannelWeightValue(channel))
	RecordChannelFailure(9) // 0.25
	assert.Equal(t, 25, effectiveChannelWeightValue(channel))

	zeroWeight := uint(0)
	channel.Weight = &zeroWeight
	assert.Equal(t, 0, effectiveChannelWeightValue(channel), "zero weight keeps original smoothing semantics")

	otherWeight := uint(20)
	channel.Weight = &otherWeight
	RecordChannelFailure(9)
	RecordChannelFailure(9)
	RecordChannelFailure(9)
	// 前面已连续失败 5 次，健康分触底 0.1：round(20*0.1)=2
	assert.Equal(t, 2, effectiveChannelWeightValue(channel))
}

func TestEffectiveKeyWeightsCombineConfigAndHealth(t *testing.T) {
	ResetChannelHealthForTest()
	t.Cleanup(ResetChannelHealthForTest)
	channel := &Channel{
		Id:  12,
		Key: "k0\nk1\nk2",
		ChannelInfo: ChannelInfo{
			IsMultiKey:      true,
			MultiKeySize:    3,
			MultiKeyMode:    constant.MultiKeyModeWeighted,
			MultiKeyWeights: map[int]int{0: 100, 1: 100},
		},
	}
	assert.Equal(t, map[int]int{0: 100, 1: 100, 2: 1}, channel.effectiveKeyWeights())

	RecordKeyFailure(12, 0)
	assert.InDelta(t, 0.5, KeyHealthScore(12, 0), 0.001)
	assert.Equal(t, map[int]int{0: 50, 1: 100, 2: 1}, channel.effectiveKeyWeights())

	RecordKeySuccess(12, 0)
	assert.Greater(t, KeyHealthScore(12, 0), 0.5)
}

func TestWeightedKeyPickAvoidsUnhealthyKey(t *testing.T) {
	ResetChannelHealthForTest()
	t.Cleanup(ResetChannelHealthForTest)
	channel := &Channel{
		Id:  13,
		Key: "k0\nk1",
		ChannelInfo: ChannelInfo{
			IsMultiKey:      true,
			MultiKeySize:    2,
			MultiKeyMode:    constant.MultiKeyModeWeighted,
			MultiKeyWeights: map[int]int{0: 1000, 1: 1000},
		},
	}
	// 把 key0 健康压到最低，key1 保持健康：统计 200 次应明显偏向 key1。
	for i := 0; i < 10; i++ {
		RecordKeyFailure(13, 0)
	}
	picks0, picks1 := 0, 0
	for i := 0; i < 200; i++ {
		weights := channel.effectiveKeyWeights()
		require.NotNil(t, weights)
		idx := pickWeightedKeyIndex([]int{0, 1}, weights)
		if idx == 0 {
			picks0++
		} else {
			picks1++
		}
	}
	assert.Less(t, picks0, picks1)
	assert.Less(t, picks0, 60, "unhealthy key gets at most a small share")
}

func TestHealthSnapshots(t *testing.T) {
	ResetChannelHealthForTest()
	t.Cleanup(ResetChannelHealthForTest)
	RecordChannelFailure(30)
	RecordKeyFailure(31, 2)
	channels := ChannelHealthSnapshot()
	require.Len(t, channels, 1)
	assert.Equal(t, 30, channels[0].ChannelID)
	assert.Less(t, channels[0].HealthScore, 1.0)
	keys := KeyHealthSnapshot()
	require.Len(t, keys, 1)
	assert.Equal(t, 31, keys[0].ChannelID)
	assert.Equal(t, 2, keys[0].KeyIndex)
	RecordChannelSuccess(30)
	RecordKeySuccess(31, 2)
	assert.Less(t, channels[0].HealthScore, ChannelHealthScore(30), "recovered score should increase")
}

func TestChannelSelectionStrategyFactors(t *testing.T) {
	ResetChannelHealthForTest()
	operation_setting.ResetChannelSelectStrategy()
	t.Cleanup(func() {
		ResetChannelHealthForTest()
		operation_setting.ResetChannelSelectStrategy()
	})
	weight := uint(100)
	channel := &Channel{Id: 77, ResponseTime: 1000, OtherInfo: `{"cost_ratio":2}`}
	channel.Weight = &weight

	assert.Equal(t, 100, channelSelectionWeight(channel), "default strategy only uses weight & health")

	require.NoError(t, operation_setting.ParseChannelSelectStrategy("latency"))
	assert.Equal(t, 50, channelSelectionWeight(channel), "1000ms latency factor .5")

	require.NoError(t, operation_setting.ParseChannelSelectStrategy("cost"))
	assert.Equal(t, 50, channelSelectionWeight(channel), "cost ratio 2 factor .5")

	require.NoError(t, operation_setting.ParseChannelSelectStrategy("balanced"))
	assert.Equal(t, 25, channelSelectionWeight(channel), "balanced applies both .5 factors")

	channel.ResponseTime = 0
	require.NoError(t, operation_setting.ParseChannelSelectStrategy("latency"))
	assert.Equal(t, 50, channelSelectionWeight(channel), "unknown latency is neutral .5")
	assert.Error(t, operation_setting.ParseChannelSelectStrategy("fastest"))
}
