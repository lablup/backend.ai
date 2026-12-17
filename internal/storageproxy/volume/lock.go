package volume

import (
	"context"
	"sync"
)

// keyedLock serializes the functions of the same key. A key that no function holds or waits for is
// forgotten.
type keyedLock struct {
	mu      sync.Mutex
	entries map[string]*keyedEntry
}

type keyedEntry struct {
	// slot holds one token while a function of the key runs.
	slot    chan struct{}
	holders int
}

func (k *keyedLock) acquire(key string) *keyedEntry {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.entries == nil {
		k.entries = map[string]*keyedEntry{}
	}
	e, ok := k.entries[key]
	if !ok {
		e = &keyedEntry{slot: make(chan struct{}, 1)}
		k.entries[key] = e
	}
	e.holders++
	return e
}

func (k *keyedLock) release(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e := k.entries[key]
	if e.holders--; e.holders == 0 {
		delete(k.entries, key)
	}
}

// do runs f when no other function of the key runs. It returns the error of ctx when ctx ends
// while it waits.
func (k *keyedLock) do(ctx context.Context, key string, f func() error) error {
	e := k.acquire(key)
	defer k.release(key)
	select {
	case e.slot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-e.slot }()
	return f()
}
