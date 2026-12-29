package model

import (
	"testing"

	"github.com/badhope/astra/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPricingIncludesModelCatalogMetadata(t *testing.T) {
	resetPricingEndpointTestTables(t)
	insertPricingEndpointChannel(t, 9001, 1, dto.ChannelOtherSettings{})
	insertPricingEndpointAbility(t, 9001, "meta-model")
	meta := &Model{
		ModelName:        "meta-model",
		Status:           1,
		ContextLength:    1000000,
		MaxOutputTokens:  128000,
		KnowledgeCutoff:  "2026-01-31",
		ReleaseDate:      "2026-06-30",
		ParameterCount:   "70B",
		InputModalities:  `["text","image","file"]`,
		OutputModalities: `["text"]`,
		Capabilities:     `["tools","reasoning","structured_output"]`,
		CacheMinTokens:   1024,
	}
	require.NoError(t, DB.Create(meta).Error)
	InvalidatePricingCache()

	var found *Pricing
	for _, item := range GetPricing() {
		if item.ModelName == "meta-model" {
			copy := item
			found = &copy
		}
	}
	require.NotNil(t, found)
	assert.Equal(t, 1000000, found.ContextLength)
	assert.Equal(t, 128000, found.MaxOutputTokens)
	assert.Equal(t, "2026-01-31", found.KnowledgeCutoff)
	assert.Equal(t, "2026-06-30", found.ReleaseDate)
	assert.Equal(t, "70B", found.ParameterCount)
	assert.Equal(t, []string{"text", "image", "file"}, found.InputModalities)
	assert.Equal(t, []string{"text"}, found.OutputModalities)
	assert.Equal(t, []string{"tools", "reasoning", "structured_output"}, found.Capabilities)
	assert.Equal(t, 1024, found.CacheMinTokens)
}
