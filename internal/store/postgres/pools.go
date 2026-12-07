package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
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
	// primaryLagQuery counts the connections of the standby and reports their replay lag.
	// The lag is NULL for a standby that caught up when there is no write, and for a role
	// without pg_monitor.
	primaryLagQuery    = `SELECT count(*), max(replay_lag) FROM pg_stat_replication WHERE application_name = $1`
	monitorRoleQuery   = `SELECT pg_has_role(current_user, 'pg_monitor', 'MEMBER')`
	standbyReplayQuery = `SELECT pg_is_in_recovery(), pg_last_wal_replay_lsn()::text`
)

// Pools is the primary pool and the optional standby pool. Build it with OpenPools.
type Pools struct {
	primary  *pgxpool.Pool
	standby  *pgxpool.Pool
	replay   *Replay
	appName  string
	interval time.Duration

	monitorOK atomic.Bool
}

// NewPools returns Pools over open pools. standby and replay are nil without a standby.
// applicationName is the application_name of the connection of the standby to the primary.
func NewPools(primary, standby *pgxpool.Pool, replay *Replay, applicationName string) *Pools {
	return &Pools{primary: primary, standby: standby, replay: replay, appName: applicationName, interval: defaultProbeInterval}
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
		return NewPools(primary, nil, nil, ""), nil
	}
	standby, err := pgxpool.NewWithConfig(ctx, c.standby.Copy())
	if err != nil {
		return nil, fmt.Errorf("open postgres standby pool: %w", err)
	}
	p := NewPools(primary, standby, NewReplay(c.standbyMaxLag, nil), c.standbyApp)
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

// ErrMonitorRole is the error of a probe when the role of the primary pool is not a member
// of pg_monitor.
var ErrMonitorRole = errors.New("the primary role is not a member of pg_monitor, which the standby replay lag needs")

// checkMonitorRole confirms once that the role of the primary pool is a member of
// pg_monitor. Without it PostgreSQL reports a NULL replay lag, which reads as no lag. A
// confirmed membership is not asked again; a missing one is asked again by the next probe.
func (p *Pools) checkMonitorRole(ctx context.Context) error {
	if p.monitorOK.Load() {
		return nil
	}
	var member bool
	if err := p.primary.QueryRow(ctx, monitorRoleQuery).Scan(&member); err != nil {
		p.replay.Invalidate()
		return fmt.Errorf("check the pg_monitor membership: %w", err)
	}
	if !member {
		p.replay.Invalidate()
		return ErrMonitorRole
	}
	p.monitorOK.Store(true)
	return nil
}

// Probe confirms the pg_monitor membership of the primary role, reads the replay lag of
// the standby from the primary and then the replay position of the standby, and records
// them. Without the membership the standby is not used. When the standby is not connected to the
// primary, cannot be read, or is not in recovery (it was promoted), the record is
// discarded and the error is returned. It does nothing without a standby.
func (p *Pools) Probe(ctx context.Context) error {
	if p.standby == nil {
		return nil
	}
	if err := p.checkMonitorRole(ctx); err != nil {
		return err
	}
	var connections int64
	var lag pgtype.Interval
	if err := p.primary.QueryRow(ctx, primaryLagQuery, p.appName).Scan(&connections, &lag); err != nil {
		return fmt.Errorf("read the standby replay lag: %w", err)
	}
	if connections == 0 {
		p.replay.Invalidate()
		return fmt.Errorf("the standby %q is not connected to the primary", p.appName)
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
	replayed, err := ParseLSN(*replayText)
	if err != nil {
		p.replay.Invalidate()
		return err
	}
	p.replay.Observe(replayed, intervalDuration(lag))
	return nil
}

// intervalDuration converts the replay lag, which has only microseconds. A NULL is zero.
func intervalDuration(i pgtype.Interval) time.Duration {
	if !i.Valid {
		return 0
	}
	return time.Duration(i.Microseconds) * time.Microsecond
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
