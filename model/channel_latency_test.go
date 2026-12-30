package model

import (
	"testing"

	"github.com/badhope/astra/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelLatencyP95DrivesSelection(t *testing.T) {
	ResetChannelLatencyForTest()
	ResetChannelHealthForTest()
	operation_setting.ResetChannelSelectStrategy()
	t.Cleanup(func() {
		ResetChannelLatencyForTest()
		ResetChannelHealthForTest()
		operation_setting.ResetChannelSelectStrategy()
	})
	for _, ms := range []int{100, 200, 300, 400, 500, 1000, 2000, 3000, 4000, 5000} {
		RecordChannelLatency(88, ms)
	}
	assert.Equal(t, 5000, ChannelLatencyP95(88))
	weight := uint(100)
	channel := &Channel{Id: 88, Weight: &weight, ResponseTime: 10}
	require.NoError(t, operation_setting.ParseChannelSelectStrategy("latency"))
	// p95=5000ms -> factor 1/(1+5)=0.1667 -> weight 17 (not relying on stale ResponseTime=10)
	assert.Equal(t, 17, channelSelectionWeight(channel))
}
