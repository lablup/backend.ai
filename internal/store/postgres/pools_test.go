package postgres_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

const (
	unreachable = "postgres://u:p@127.0.0.1:1/db"
	maxLag      = 5 * time.Second
	appName     = "standby-1"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func (c *clock) advance(d time.Duration) { c.now = c.now.Add(d) }

func lazyPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	cfg, err := postgres.Options{URL: url}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := postgres.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestOptionsCompleteStandby(t *testing.T) {
	const url = "postgres://u:p@localhost:5432/db"
	const standby = "postgres://u:p@localhost:5433/db"
	tests := []struct {
		name    string
		opts    postgres.Options
		wantErr bool
	}{
		{name: "no standby", opts: postgres.Options{URL: url}},
		{name: "standby with defaults", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyApplicationName: appName}},
		{name: "standby with limits", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyApplicationName: appName, StandbyMaxLag: 3 * time.Second, StandbyProbeInterval: 500 * time.Millisecond}},
		{name: "invalid standby url", opts: postgres.Options{URL: url, StandbyURL: "postgres://u@localhost:notaport/db", StandbyApplicationName: appName}, wantErr: true},
		{name: "standby without an application name", opts: postgres.Options{URL: url, StandbyURL: standby}, wantErr: true},
		{name: "application name without a standby", opts: postgres.Options{URL: url, StandbyApplicationName: appName}},
		{name: "negative max lag", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyApplicationName: appName, StandbyMaxLag: -time.Second}, wantErr: true},
		{name: "interval over max lag", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyApplicationName: appName, StandbyMaxLag: time.Second, StandbyProbeInterval: 2 * time.Second}, wantErr: true},
		{name: "short max lag lowers the default interval", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyApplicationName: appName, StandbyMaxLag: 500 * time.Millisecond}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.opts.Complete()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Complete() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestOpenPoolsWithoutStandby(t *testing.T) {
	cfg, err := postgres.Options{URL: unreachable}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pools, err := postgres.OpenPools(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pools.Close()
	if pools.HasStandby() {
		t.Error("HasStandby() = true, want false")
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got != pools.Primary() {
		t.Error("ReadStandby without a standby must use the primary")
	}
	if err := pools.Probe(t.Context()); err != nil {
		t.Errorf("Probe() without a standby = %v, want nil", err)
	}
	if err := pools.Watch(t.Context()); err != nil {
		t.Errorf("Watch() without a standby = %v, want nil", err)
	}
}

func TestOpenPoolsWithStandbyIsLazy(t *testing.T) {
	cfg, err := postgres.Options{URL: unreachable, StandbyURL: unreachable, StandbyApplicationName: appName}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pools, err := postgres.OpenPools(t.Context(), cfg)
	if err != nil {
		t.Fatalf("OpenPools() must not connect: %v", err)
	}
	defer pools.Close()
	if !pools.HasStandby() {
		t.Error("HasStandby() = false, want true")
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got != pools.Primary() {
		t.Error("ReadStandby before the first replay position must use the primary")
	}
}

func TestPick(t *testing.T) {
	primary := lazyPool(t, unreachable)
	standby := lazyPool(t, unreachable)
	need := postgres.Positions{User: 100, Permission: 200}

	tests := []struct {
		name   string
		target postgres.ReadTarget
		setup  func(r *postgres.Replay, c *clock)
		want   *pgxpool.Pool
	}{
		{
			name:   "an undeclared target is the primary",
			target: postgres.ReadTarget(0),
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 0) },
			want:   primary,
		},
		{
			name:   "primary declared",
			target: postgres.ReadPrimary,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 0) },
			want:   primary,
		},
		{
			name:   "both positions replayed",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 0) },
			want:   standby,
		},
		{
			name:   "replayed exactly the positions",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(200, 0) },
			want:   standby,
		},
		{
			name:   "user position not replayed",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(99, 0) },
			want:   primary,
		},
		{
			name:   "permission position not replayed",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(199, 0) },
			want:   primary,
		},
		{
			name:   "no replay position yet",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) {},
			want:   primary,
		},
		{
			name:   "stale replay position",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(300, 0)
				c.advance(maxLag + time.Millisecond)
			},
			want: primary,
		},
		{
			name:   "replay position at the limit is fresh",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(300, 0)
				c.advance(maxLag)
			},
			want: standby,
		},
		{
			name:   "discarded replay position",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(300, 0)
				r.Invalidate()
			},
			want: primary,
		},
		{
			name:   "no replay lag",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 0) },
			want:   standby,
		},
		{
			name:   "replay lag under the limit",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, maxLag-time.Millisecond) },
			want:   standby,
		},
		{
			name:   "replay lag at the limit",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, maxLag) },
			want:   standby,
		},
		{
			name:   "replay lag over the limit",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, maxLag+time.Millisecond) },
			want:   primary,
		},
		{
			name:   "caught up after a lag",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(300, 2*maxLag)
				c.advance(time.Second)
				r.Observe(400, 0)
			},
			want: standby,
		},
		{
			name:   "discarded after a record",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(300, 0)
				r.Invalidate()
			},
			want: primary,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &clock{now: time.Unix(1000, 0)}
			replay := postgres.NewReplay(maxLag, c.Now)
			tt.setup(replay, c)
			pools := postgres.NewPools(primary, standby, replay, appName)
			if got := pools.Pick(tt.target, need); got != tt.want {
				t.Errorf("Pick() chose the wrong pool, want primary=%v", tt.want == primary)
			}
		})
	}
}

func TestPickPermissionOnly(t *testing.T) {
	primary := lazyPool(t, unreachable)
	standby := lazyPool(t, unreachable)
	need := postgres.Positions{User: 400, Permission: 200}
	tests := []struct {
		name     string
		target   postgres.ReadTarget
		replayed postgres.LSN
		want     *pgxpool.Pool
	}{
		{"user position not replayed, permission replayed", postgres.ReadStandbyPermissionOnly, 250, standby},
		{"permission position not replayed", postgres.ReadStandbyPermissionOnly, 199, primary},
		{"both replayed", postgres.ReadStandbyPermissionOnly, 500, standby},
		{"ReadStandby still needs the user position", postgres.ReadStandby, 250, primary},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &clock{now: time.Unix(1000, 0)}
			replay := postgres.NewReplay(maxLag, c.Now)
			replay.Observe(tt.replayed, 0)
			pools := postgres.NewPools(primary, standby, replay, appName)
			if got := pools.Pick(tt.target, need); got != tt.want {
				t.Errorf("Pick() chose the wrong pool, want primary=%v", tt.want == primary)
			}
		})
	}
}

func TestPickPermissionOnlyWithoutAStandby(t *testing.T) {
	primary := lazyPool(t, unreachable)
	pools := postgres.NewPools(primary, nil, nil, "")
	if got := pools.Pick(postgres.ReadStandbyPermissionOnly, postgres.Positions{}); got != primary {
		t.Error("without a standby the primary is used")
	}
}

func TestProbeStandbyUnreachable(t *testing.T) {
	primary := dbtest.New(t)
	standby := lazyPool(t, unreachable)
	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	replay.Observe(300, 0)
	pools := postgres.NewPools(primary, standby, replay, appName)

	if err := pools.Probe(t.Context()); err == nil {
		t.Fatal("Probe() error = nil, want an error")
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got != primary {
		t.Error("an unreachable standby must use the primary")
	}
}

func TestProbeDiscardsAStandbyNotConnectedToThePrimary(t *testing.T) {
	primary := dbtest.New(t)
	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	replay.Observe(300, 0)
	// pg_stat_replication of this server has no row of the application name.
	pools := postgres.NewPools(primary, primary, replay, appName)

	if err := pools.Probe(t.Context()); err == nil {
		t.Fatal("Probe() error = nil, want an error for a standby that is not connected")
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got != primary {
		t.Error("a standby that is not connected must not be used")
	}
}

func TestProbeChecksThePrimaryRoleOnce(t *testing.T) {
	admin := dbtest.New(t)
	ctx := t.Context()
	standby := lazyPool(t, unreachable)
	id := strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", "")
	role := "mon_" + id[len(id)-12:]

	u, err := url.Parse(dbtest.URL(t, admin))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, "pw")
	if _, err := admin.Exec(ctx, "CREATE ROLE "+role+" LOGIN PASSWORD 'pw'"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.WithoutCancel(ctx), "DROP ROLE "+role) })

	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	replay.Observe(300, 0)
	pools := postgres.NewPools(lazyPool(t, u.String()), standby, replay, appName)

	if err := pools.Probe(ctx); !errors.Is(err, postgres.ErrMonitorRole) {
		t.Fatalf("Probe() without pg_monitor = %v, want ErrMonitorRole", err)
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got == standby {
		t.Error("the standby must not be used without pg_monitor")
	}

	if _, err := admin.Exec(ctx, "GRANT pg_monitor TO "+role); err != nil {
		t.Fatal(err)
	}
	err = pools.Probe(ctx)
	if err == nil || errors.Is(err, postgres.ErrMonitorRole) {
		t.Fatalf("Probe() after the grant = %v, want the error of a standby that is not connected", err)
	}

	if _, err := admin.Exec(ctx, "REVOKE pg_monitor FROM "+role); err != nil {
		t.Fatal(err)
	}
	err = pools.Probe(ctx)
	if err == nil || errors.Is(err, postgres.ErrMonitorRole) {
		t.Errorf("Probe() after the revoke = %v, want no new check of the role", err)
	}
}

func TestProbeRoleCheckFailureDiscardsTheRecord(t *testing.T) {
	primary := lazyPool(t, unreachable)
	standby := lazyPool(t, unreachable)
	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	replay.Observe(300, 0)
	pools := postgres.NewPools(primary, standby, replay, appName)

	if err := pools.Probe(t.Context()); err == nil {
		t.Fatal("Probe() error = nil, want an error")
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got == standby {
		t.Error("the standby must not be used when the role is not checked")
	}
}

func TestIntervalDuration(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	tests := []struct {
		query string
		want  time.Duration
	}{
		{`SELECT NULL::interval`, 0},
		{`SELECT interval '0'`, 0},
		{`SELECT interval '1.5 seconds'`, 1500 * time.Millisecond},
		{`SELECT interval '00:00:07.000250'`, 7*time.Second + 250*time.Microsecond},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			var i pgtype.Interval
			if err := pool.QueryRow(ctx, tt.query).Scan(&i); err != nil {
				t.Fatal(err)
			}
			if got := postgres.IntervalDuration(i); got != tt.want {
				t.Errorf("IntervalDuration() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestProbePrimaryUnreachable(t *testing.T) {
	primary := lazyPool(t, unreachable)
	standby := lazyPool(t, unreachable)
	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	pools := postgres.NewPools(primary, standby, replay, appName)
	if err := pools.Probe(t.Context()); err == nil {
		t.Fatal("Probe() error = nil, want an error")
	}
}
