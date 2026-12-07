package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ReadTarget is the server an operation declares to read from. The zero value is the
// primary, so an operation that declares nothing reads from the primary.
type ReadTarget uint8

const (
	// ReadPrimary reads from the primary.
	ReadPrimary ReadTarget = iota
	// ReadStandby reads from the standby when it replayed the positions the read has to
	// see, and from the primary otherwise.
	ReadStandby
	// ReadStandbyPermissionOnly is ReadStandby for a read that does not need the writes
	// of the requesting user: it checks the permission position only. The permission
	// decision runs in the standby transaction, so that position is always checked.
	ReadStandbyPermissionOnly
)

const (
	primaryPositionQuery = `SELECT pg_current_wal_lsn()::text`
	standbyReplayQuery   = `SELECT pg_is_in_recovery(), pg_last_wal_replay_lsn()::text`
)

// Pools is the primary pool and the optional standby pool. Build it with OpenPools.
type Pools struct {
	primary  *pgxpool.Pool
	standby  *pgxpool.Pool
	replay   *Replay
	interval time.Duration
}

// NewPools returns Pools over open pools. standby and replay are nil without a standby.
func NewPools(primary, standby *pgxpool.Pool, replay *Replay) *Pools {
	return &Pools{primary: primary, standby: standby, replay: replay, interval: defaultProbeInterval}
}

// OpenPools opens the primary pool and, when the config has a standby URL, the standby
// pool. Neither connects until the first use.
func OpenPools(ctx context.Context, c Config) (_ *Pools, err error) {
	primary, err := Open(ctx, c)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			primary.Close()
		}
	}()
	if c.standby == nil {
		return NewPools(primary, nil, nil), nil
	}
	standby, err := pgxpool.NewWithConfig(ctx, c.standby.Copy())
	if err != nil {
		return nil, fmt.Errorf("open postgres standby pool: %w", err)
	}
	p := NewPools(primary, standby, NewReplay(c.standbyMaxLag, nil))
	p.interval = c.probeInterval
	return p, nil
}

// Primary returns the primary pool, for writes and for every read that is not declared
// ReadStandby.
func (p *Pools) Primary() *pgxpool.Pool { return p.primary }

// HasStandby reports whether a standby is configured.
func (p *Pools) HasStandby() bool { return p.standby != nil }

// Pick returns the pool a read declared as target runs on. It is the standby only when
// the target is ReadStandby and the standby replayed both positions of need without
// lagging, or the target is ReadStandbyPermissionOnly and it replayed the permission
// position; any other case is the primary.
func (p *Pools) Pick(target ReadTarget, need Positions) *pgxpool.Pool {
	if p.standby == nil {
		return p.primary
	}
	switch target {
	case ReadStandby:
	case ReadStandbyPermissionOnly:
		need.User = 0
	case ReadPrimary:
		return p.primary
	default:
		return p.primary
	}
	if !p.replay.Covers(need) {
		return p.primary
	}
	return p.standby
}

// Close closes both pools.
func (p *Pools) Close() {
	p.primary.Close()
	if p.standby != nil {
		p.standby.Close()
	}
}

// Probe reads the write position of the primary and then the replay position of the
// standby, and records them. When the standby cannot be read, or is not in recovery (it
// was promoted), the recorded position is discarded and the error is returned. It does
// nothing without a standby.
func (p *Pools) Probe(ctx context.Context) error {
	if p.standby == nil {
		return nil
	}
	var primaryText string
	if err := p.primary.QueryRow(ctx, primaryPositionQuery).Scan(&primaryText); err != nil {
		return fmt.Errorf("read the primary write position: %w", err)
	}
	var inRecovery bool
	var replayText *string
	if err := p.standby.QueryRow(ctx, standbyReplayQuery).Scan(&inRecovery, &replayText); err != nil {
		p.replay.Invalidate()
		return fmt.Errorf("read the standby replay position: %w", err)
	}
	if !inRecovery || replayText == nil {
		p.replay.Invalidate()
		return errors.New("the standby is not in recovery")
	}
	primary, err := ParseLSN(primaryText)
	if err != nil {
		return err
	}
	replayed, err := ParseLSN(*replayText)
	if err != nil {
		p.replay.Invalidate()
		return err
	}
	p.replay.Observe(primary, replayed)
	return nil
}

// Watch probes the standby every interval until ctx ends. It logs a failure once until
// the next success. It returns at once without a standby.
func (p *Pools) Watch(ctx context.Context) error {
	if p.standby == nil {
		return nil
	}
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	failing := false
	for {
		err := p.probeWithin(ctx, p.interval)
		switch {
		case err != nil && ctx.Err() == nil && !failing:
			slog.WarnContext(ctx, "standby probe failed; reads go to the primary", "error", err)
			failing = true
		case err == nil && failing:
			slog.InfoContext(ctx, "standby probe recovered")
			failing = false
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (p *Pools) probeWithin(ctx context.Context, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return p.Probe(ctx)
}
