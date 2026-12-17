package volume

import "sync"

// keyedLock serializes the functions of the same key. A key that no function holds or waits for is
// forgotten.
type keyedLock struct {
	mu      sync.Mutex
	entries map[string]*keyedEntry
}

type keyedEntry struct {
	mu      sync.Mutex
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
		e = &keyedEntry{}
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

// do runs f when no other function of the key runs.
func (k *keyedLock) do(key string, f func() error) error {
	e := k.acquire(key)
	defer k.release(key)
	e.mu.Lock()
	defer e.mu.Unlock()
	return f()
}
