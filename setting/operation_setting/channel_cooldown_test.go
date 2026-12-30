package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseChannelCooldownSetting(t *testing.T) {
	cfg, err := ParseChannelCooldownSetting(" 15, 5, 90, 45 ")
	require.NoError(t, err)
	assert.Equal(t, ChannelCooldownSetting{RateLimitSeconds: 15, TransientSeconds: 5, QuotaSeconds: 90, BreakerSeconds: 45}, cfg)
	assert.Equal(t, "15,5,90,45", cfg.String())

	for _, bad := range []string{"", "1,2,3", "1,2,3,4,5", "-1,2,3,4", "1,x,3,4", "1,2,3,999999"} {
		_, err := ParseChannelCooldownSetting(bad)
		assert.Error(t, err, bad)
	}
}

func TestUpdateChannelCooldownSettingKeepsOldOnError(t *testing.T) {
	ResetChannelCooldownSetting()
	t.Cleanup(ResetChannelCooldownSetting)
	require.NoError(t, UpdateChannelCooldownSetting("1,2,3,4"))
	assert.Equal(t, 1, ChannelCooldown.RateLimitSeconds)
	assert.Error(t, UpdateChannelCooldownSetting("bad"))
	assert.Equal(t, 1, ChannelCooldown.RateLimitSeconds, "invalid config must not clobber current value")
}
