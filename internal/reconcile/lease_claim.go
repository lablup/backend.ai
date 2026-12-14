package reconcile

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/lablup/backend.ai/internal/domain/worker"
)

// leaseClaim keeps one lease name for this server. hold acquires the lease when this
// server does not hold it and renews it when it does.
//
//   - TryAcquire false means another holder has the lease; the next hold tries again.
//   - Renew false drops the lease.
//   - The lease expires the TTL after the last successful TryAcquire or Renew was sent. A
//     Renew error keeps the lease until then; Renew runs with that time as its deadline,
//     and an expired lease is dropped without a Renew.
//   - TryAcquire and Release wait at most a third of the TTL.
//   - slots counts the leases this server holds or is acquiring, shared by its claims. An
//     acquire waits delay for each other slot first, so of servers that try at the same
//     time the one that holds fewer leases tends to acquire first.
type leaseClaim struct {
	name   string
	holder string
	ttl    time.Duration
	leases LeaseStore
	clock  Clock
	slots  *atomic.Int64
	delay  time.Duration

	// held is the lease this server holds, nil when it holds none.
	held    *worker.Lease
	expires time.Time
}

// hold acquires or renews the lease and reports whether this server holds it now.
func (c *leaseClaim) hold(ctx context.Context) bool {
	if c.held == nil {
		c.acquire(ctx)
	} else {
		c.renew(ctx)
	}
	return c.held != nil
}

// release gives the held lease up, also after ctx ended. It does nothing when no lease is
// held.
func (c *leaseClaim) release(ctx context.Context) {
	l := c.held
	if l == nil {
		return
	}
	c.drop()
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.ttl/3)
	defer cancel()
	// deferrelease: a Release call runs only in a defer.
	defer func() {
		if err := c.leases.Release(rctx, *l); err != nil {
			slog.WarnContext(ctx, "release lease failed", "lease", c.name, "term", l.Term, "error", err)
		}
	}()
}

// drop forgets the held lease and frees its slot.
func (c *leaseClaim) drop() {
	c.held = nil
	c.slots.Add(-1)
}

func (c *leaseClaim) acquire(ctx context.Context) {
	slot := c.slots.Add(1) - 1
	acquired := false
	defer func() {
		if !acquired {
			c.slots.Add(-1)
		}
	}()
	if slot > 0 && c.delay > 0 {
		select {
		case <-ctx.Done():
			return
		case <-c.clock.After(time.Duration(slot) * c.delay):
		}
	}
	actx, cancel := context.WithTimeout(ctx, c.ttl/3)
	defer cancel()
	sent := c.clock.Now()
	l, ok, err := c.leases.TryAcquire(actx, c.name, c.holder, c.ttl)
	switch {
	case err != nil:
		slog.WarnContext(ctx, "acquire lease failed", "lease", c.name, "error", err)
	case !ok:
		slog.DebugContext(ctx, "lease held by another holder", "lease", c.name)
	default:
		slog.InfoContext(ctx, "lease acquired", "lease", c.name, "holder", c.holder, "term", l.Term)
		c.held = &l
		c.expires = sent.Add(c.ttl)
		acquired = true
	}
}

func (c *leaseClaim) renew(ctx context.Context) {
	sent := c.clock.Now()
	if !sent.Before(c.expires) {
		slog.WarnContext(ctx, "lease expired before it was renewed", "lease", c.name, "term", c.held.Term)
		c.drop()
		return
	}
	rctx, cancel := context.WithTimeout(ctx, c.expires.Sub(sent))
	defer cancel()
	ok, err := c.leases.Renew(rctx, *c.held, c.ttl)
	switch {
	case err != nil && c.clock.Now().Before(c.expires):
		slog.WarnContext(ctx, "renew lease failed; trying again", "lease", c.name, "term", c.held.Term, "error", err)
	case err != nil:
		slog.WarnContext(ctx, "renew lease failed and the lease expired", "lease", c.name, "term", c.held.Term, "error", err)
		c.drop()
	case !ok:
		slog.WarnContext(ctx, "lease lost", "lease", c.name, "term", c.held.Term)
		c.drop()
	default:
		c.expires = sent.Add(c.ttl)
	}
}
