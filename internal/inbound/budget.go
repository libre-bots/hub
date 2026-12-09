package inbound

import (
	"context"
	"io"
	"sync"
)

// budget limits how many bytes of payloads are held at once; a reservation waits until enough is free.
type budget struct {
	mu      sync.Mutex
	free    int64
	changed chan struct{}
}

func newBudget(size int64) *budget {
	return &budget{free: size, changed: make(chan struct{})}
}

func (b *budget) reserve(ctx context.Context, n int64) error {
	for {
		b.mu.Lock()
		if b.free >= n {
			b.free -= n
			b.mu.Unlock()
			return nil
		}
		changed := b.changed
		b.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (b *budget) release(n int64) {
	if n == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.free += n
	close(b.changed)
	b.changed = make(chan struct{})
}

// reservingReader reserves each chunk before it reads it, for a body of unknown length.
type reservingReader struct {
	ctx      context.Context
	budget   *budget
	r        io.Reader
	reserved int64
}

const readChunk = 64 << 10

func (rr *reservingReader) Read(p []byte) (int, error) {
	if len(p) > readChunk {
		p = p[:readChunk]
	}
	want := int64(len(p))
	if err := rr.budget.reserve(rr.ctx, want); err != nil {
		return 0, errBudget
	}
	n, err := rr.r.Read(p)
	rr.budget.release(want - int64(n))
	rr.reserved += int64(n)
	return n, err
}
