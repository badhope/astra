package controller

import (
	"bytes"
	"sync"
)

// xjAgentHookBuffer keeps at most limit bytes of hook output while still
// reporting every write as successful, so a chatty hook cannot grow memory
// without bound or fail with a short-write error.
type xjAgentHookBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func newXjAgentHookBuffer(limit int) *xjAgentHookBuffer {
	if limit <= 0 {
		limit = 64 << 10
	}
	return &xjAgentHookBuffer{limit: limit}
}

func (b *xjAgentHookBuffer) Write(p []byte) (int, error) {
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

func (b *xjAgentHookBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
