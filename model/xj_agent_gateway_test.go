package model

import (
	"testing"

	"github.com/badhope/astra/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGetGroupModelGatewayStats(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	prevDB, prevType := DB, common.MainDatabaseType()
	DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	initCol()
	t.Cleanup(func() {
		DB = prevDB
		common.SetMainDatabaseType(prevType)
		initCol()
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&Channel{}, &Ability{}))

	p5, p2 := int64(5), int64(2)
	channels := []Channel{
		{Id: 1, Key: "k1", Status: common.ChannelStatusEnabled, Group: "default"},
		{Id: 2, Key: "k2", Status: common.ChannelStatusEnabled, Group: "default"},
		{Id: 3, Key: "k3", Status: common.ChannelStatusManuallyDisabled, Group: "default"},
		{Id: 4, Key: "k4", Status: common.ChannelStatusEnabled, Group: "default"},
		{Id: 5, Key: "k5", Status: common.ChannelStatusEnabled, Group: "default"},
	}
	require.NoError(t, db.Create(&channels).Error)
	abilities := []Ability{
		{Group: "default", Model: "gpt-6.3-astra-OLG01", ChannelId: 1, Enabled: true, Priority: &p5, Weight: 10},
		{Group: "default", Model: "gpt-6.3-astra-OLG01", ChannelId: 2, Enabled: true, Priority: &p2, Weight: 3},
		{Group: "default", Model: "gpt-disabled-channel", ChannelId: 3, Enabled: true},
		{Group: "default", Model: "gpt-disabled-ability", ChannelId: 4, Enabled: false},
		{Group: "vip", Model: "gpt-other-group", ChannelId: 5, Enabled: true},
	}
	require.NoError(t, db.Create(&abilities).Error)

	stats, err := GetGroupModelGatewayStats("default", nil)
	require.NoError(t, err)
	require.Len(t, stats, 1)
	got, ok := stats["gpt-6.3-astra-OLG01"]
	require.True(t, ok)
	require.Equal(t, int64(2), got.ChannelCount, "only enabled abilities on enabled channels count")
	require.Equal(t, int64(5), got.MaxPriority)
	require.Equal(t, int64(13), got.TotalWeight)

	filtered, err := GetGroupModelGatewayStats("default", []string{"gpt-disabled-channel", "gpt-6.3-astra-OLG01"})
	require.NoError(t, err)
	require.Len(t, filtered, 1, "stale ability on disabled channel must not be reported")
	require.Equal(t, int64(2), filtered["gpt-6.3-astra-OLG01"].ChannelCount)
}

func TestGetGroupModelGatewayStatsInvalidInput(t *testing.T) {
	prev := DB
	DB = nil
	t.Cleanup(func() { DB = prev })
	if _, err := GetGroupModelGatewayStats("default", nil); err == nil {
		t.Fatal("nil DB should return error so callers can degrade safely")
	}
}
