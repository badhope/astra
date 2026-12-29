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
