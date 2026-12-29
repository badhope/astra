package controller

import (
	"bytes"
	"sync"
)

// astraAgentHookBuffer keeps at most limit bytes of hook output while still
// reporting every write as successful, so a chatty hook cannot grow memory
// without bound or fail with a short-write error.
type astraAgentHookBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func newAstraAgentHookBuffer(limit int) *astraAgentHookBuffer {
	if limit <= 0 {
		limit = 64 << 10
	}
	return &astraAgentHookBuffer{limit: limit}
}

func (b *astraAgentHookBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if remaining := b.limit - b.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			b.buf.Write(p[:remaining])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *astraAgentHookBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
