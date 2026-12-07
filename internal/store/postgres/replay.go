package postgres

import (
	"sync"
	"time"
)

// Replay holds the replay position and the replay lag of the standby that the server
// read last, and judges whether the standby is usable. It is safe for concurrent use.
//
// The standby lags when its replay lag is over maxLag. A record read longer than maxLag
// ago is stale.
type Replay struct {
	maxLag time.Duration
	now    func() time.Time

	mu      sync.Mutex
	valid   bool
	lsn     LSN
	at      time.Time
	lagging bool
}

// NewReplay returns a Replay with the lag limit maxLag. A nil now means time.Now.
func NewReplay(maxLag time.Duration, now func() time.Time) *Replay {
	if now == nil {
		now = time.Now
	}
	return &Replay{maxLag: maxLag, now: now}
}

// Observe records the replay position of the standby and its replay lag, which the
// primary reports in pg_stat_replication. A lag of zero stands for NULL: the standby
// caught up and there is no write to replay.
func (r *Replay) Observe(replayed LSN, lag time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.valid = true
	r.lsn = replayed
	r.at = r.now()
	r.lagging = lag > r.maxLag
}

// Invalidate discards the record: the standby could not be read, it is not connected to
// the primary, or the primary changed. The standby is not used until the next Observe.
func (r *Replay) Invalidate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.valid = false
	r.lagging = false
}

// Covers reports whether the standby is usable for a read that has to see need: the
// record is fresh, the standby does not lag, and it replayed both positions.
func (r *Replay) Covers(need Positions) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.valid || r.lagging || r.now().Sub(r.at) > r.maxLag {
		return false
	}
	return r.lsn >= need.User && r.lsn >= need.Permission
}
