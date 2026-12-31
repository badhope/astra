package service

import (
	"errors"
	"testing"

	"github.com/badhope/astra/relaykit/types"
	"github.com/stretchr/testify/assert"
)

func TestFallbackChainParsing(t *testing.T) {
	chain := FallbackChain("gpt-a", " gpt-b , gpt-a, bad model, gpt-c,gpt-b, gpt-d,gpt-e,gpt-f,gpt-g")
	assert.Equal(t, []string{"gpt-a", "gpt-b", "gpt-c", "gpt-d", "gpt-e", "gpt-f"}, chain)
	assert.Equal(t, []string{"gpt-a"}, FallbackChain("gpt-a", ""))
	assert.Equal(t, []string{}, FallbackChain("", ""))
	assert.Equal(t, []string{"gpt-a"}, FallbackChain("gpt-a", "gpt-a"))
	assert.Equal(t, []string{"gpt-a", "gpt-b"}, FallbackChain("gpt-a", "gpt-b\n"))
	assert.Equal(t, []string{"gpt-a"}, FallbackChain("gpt-a", string(make([]byte, 3000))))
}

func TestFallbackEligibleError(t *testing.T) {
	assert.False(t, FallbackEligibleError(nil))
	assert.True(t, FallbackEligibleError(types.NewError(errors.New("upstream down"), types.ErrorCodeBadResponseStatusCode, types.ErrOptionWithStatusCode(502))))
	assert.True(t, FallbackEligibleError(types.NewError(errors.New("rate limited"), types.ErrorCodeBadResponseStatusCode, types.ErrOptionWithStatusCode(429))))
	assert.True(t, FallbackEligibleError(types.NewError(errors.New("no channel"), types.ErrorCodeGetChannelFailed)))
	assert.False(t, FallbackEligibleError(types.NewError(errors.New("bad input"), types.ErrorCodeInvalidRequest, types.ErrOptionWithStatusCode(400))))
	assert.False(t, FallbackEligibleError(types.NewError(errors.New("content filtered"), types.ErrorCodeBadResponse, types.ErrOptionWithStatusCode(400))))
}
