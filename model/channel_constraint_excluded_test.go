package model

import (
	"testing"

	"github.com/badhope/astra/dto"
	"github.com/stretchr/testify/assert"
)

func TestChannelSatisfiesExcludedChannelsFilter(t *testing.T) {
	ch := &Channel{Id: 5}
	ok, kind := ChannelSatisfiesFilters(ch, "m", []dto.ChannelFilter{
		{Kind: dto.FilterExcludedChannels, ExcludedChannelIDs: []int{4, 5}},
	})
	assert.False(t, ok)
	assert.Equal(t, dto.FilterExcludedChannels, kind)

	ok, _ = ChannelSatisfiesFilters(ch, "m", []dto.ChannelFilter{
		{Kind: dto.FilterExcludedChannels, ExcludedChannelIDs: []int{7, 8}},
	})
	assert.True(t, ok)
}
