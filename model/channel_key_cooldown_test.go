package model

import (
	"testing"
	"time"

	"github.com/badhope/astra/common"
	"github.com/stretchr/testify/assert"
)

func TestMultiKeyCooldownSkipsAndRecovers(t *testing.T) {
	ResetChannelHealthForTest()
	t.Cleanup(ResetChannelHealthForTest)
	fixed := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	keyCooldownNow = func() time.Time { return fixed }

	channel := &Channel{
		Id:          901,
		Key:         "k0\nk1",
		ChannelInfo: ChannelInfo{IsMultiKey: true, MultiKeyMode: "random", MultiKeyStatusList: map[int]int{0: common.ChannelStatusEnabled, 1: common.ChannelStatusEnabled}},
	}
	MarkKeyCooldown(901, 0, 30*time.Second)
	assert.True(t, KeyCoolingDown(901, 0))
	assert.False(t, KeyCoolingDown(901, 1))

	for i := 0; i < 4; i++ {
		_, idx, err := channel.GetNextEnabledKey()
		if err != nil {
			t.Fatalf("GetNextEnabledKey err: %v / %#v", err, err)
		}
		assert.Equal(t, 1, idx, "cooling key 0 is skipped while key 1 is available")
	}

	// expired cooldown -> key 0 returns to rotation (passive probe recovery)
	keyCooldownNow = func() time.Time { return fixed.Add(31 * time.Second) }
	assert.False(t, KeyCoolingDown(901, 0))

	// when every key is cooling, selection falls back to enabled candidates instead of dead-ending
	MarkKeyCooldown(901, 0, time.Minute)
	MarkKeyCooldown(901, 1, time.Minute)
	_, _, err := channel.GetNextEnabledKey()
	if err != nil {
		t.Fatalf("all-cooling selection err: %T %+v", err, err)
	}

	// success clears cooldown immediately
	MarkKeyCooldown(902, 0, time.Minute)
	RecordKeySuccess(902, 0)
	assert.False(t, KeyCoolingDown(902, 0))
}
