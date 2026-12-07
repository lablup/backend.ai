package postgres

import (
	"sync"
	"time"
)

// maxPending bounds the primary positions a Replay keeps while the standby replays none
// of them.
const maxPending = 4096

type observation struct {
	lsn LSN
	at  time.Time
}

// Replay holds the replay position of the standby that the server read last, and judges
// whether the standby is usable. It is safe for concurrent use.
//
// The standby lags when it has not replayed a position the primary had more than maxLag
// ago. A replay position read longer than maxLag ago is stale.
type Replay struct {
	maxLag time.Duration
	now    func() time.Time

	mu      sync.Mutex
	valid   bool
	lsn     LSN
	at      time.Time
	lagging bool
	pending []observation
}

// NewReplay returns a Replay with the lag limit maxLag. A nil now means time.Now.
func NewReplay(maxLag time.Duration, now func() time.Time) *Replay {
	if now == nil {
		now = time.Now
	}
	return &Replay{maxLag: maxLag, now: now}
}

// Observe records the replay position of the standby and the write position of the
// primary, read one after the other.
func (r *Replay) Observe(primary, replayed LSN) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.valid = true
	r.lsn = replayed
	r.at = now

	i := 0
	for i < len(r.pending) && r.pending[i].lsn <= replayed {
		i++
	}
	r.pending = r.pending[i:]
	if primary > replayed && (len(r.pending) == 0 || r.pending[len(r.pending)-1].lsn < primary) {
		r.pending = append(r.pending, observation{lsn: primary, at: now})
		if len(r.pending) > maxPending {
			r.pending = r.pending[len(r.pending)-maxPending:]
		}
	}
	r.lagging = len(r.pending) > 0 && now.Sub(r.pending[0].at) > r.maxLag
}

// Invalidate discards the replay position and the lag record: the standby could not be
// read, or the primary changed. The standby is not used until the next Observe.
func (r *Replay) Invalidate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.valid = false
	r.lagging = false
	r.pending = nil
}

// Covers reports whether the standby is usable for a read that has to see need: the
// position is fresh, the standby does not lag, and it replayed both positions.
func (r *Replay) Covers(need Positions) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.valid || r.lagging || r.now().Sub(r.at) > r.maxLag {
		return false
	}
	return r.lsn >= need.User && r.lsn >= need.Permission
}
