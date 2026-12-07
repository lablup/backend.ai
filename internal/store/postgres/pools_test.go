package postgres_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

const (
	unreachable = "postgres://u:p@127.0.0.1:1/db"
	maxLag      = 5 * time.Second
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
		{name: "standby with defaults", opts: postgres.Options{URL: url, StandbyURL: standby}},
		{name: "standby with limits", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyMaxLag: 3 * time.Second, StandbyProbeInterval: 500 * time.Millisecond}},
		{name: "invalid standby url", opts: postgres.Options{URL: url, StandbyURL: "postgres://u@localhost:notaport/db"}, wantErr: true},
		{name: "negative max lag", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyMaxLag: -time.Second}, wantErr: true},
		{name: "interval over max lag", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyMaxLag: time.Second, StandbyProbeInterval: 2 * time.Second}, wantErr: true},
		{name: "short max lag lowers the default interval", opts: postgres.Options{URL: url, StandbyURL: standby, StandbyMaxLag: 500 * time.Millisecond}},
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
	cfg, err := postgres.Options{URL: unreachable, StandbyURL: unreachable}.Complete()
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
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 300) },
			want:   primary,
		},
		{
			name:   "primary declared",
			target: postgres.ReadPrimary,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 300) },
			want:   primary,
		},
		{
			name:   "both positions replayed",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 300) },
			want:   standby,
		},
		{
			name:   "replayed exactly the positions",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(200, 200) },
			want:   standby,
		},
		{
			name:   "user position not replayed",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 99) },
			want:   primary,
		},
		{
			name:   "permission position not replayed",
			target: postgres.ReadStandby,
			setup:  func(r *postgres.Replay, c *clock) { r.Observe(300, 199) },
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
				r.Observe(300, 300)
				c.advance(maxLag + time.Millisecond)
			},
			want: primary,
		},
		{
			name:   "replay position at the limit is fresh",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(300, 300)
				c.advance(maxLag)
			},
			want: standby,
		},
		{
			name:   "discarded replay position",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(300, 300)
				r.Invalidate()
			},
			want: primary,
		},
		{
			name:   "lag over the limit",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(500, 300)
				c.advance(maxLag + time.Millisecond)
				r.Observe(600, 300)
			},
			want: primary,
		},
		{
			name:   "lag within the limit",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(500, 300)
				c.advance(maxLag - time.Second)
				r.Observe(600, 300)
			},
			want: standby,
		},
		{
			name:   "caught up after a lag",
			target: postgres.ReadStandby,
			setup: func(r *postgres.Replay, c *clock) {
				r.Observe(500, 300)
				c.advance(maxLag + time.Millisecond)
				r.Observe(600, 300)
				c.advance(time.Second)
				r.Observe(700, 600)
			},
			want: standby,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &clock{now: time.Unix(1000, 0)}
			replay := postgres.NewReplay(maxLag, c.Now)
			tt.setup(replay, c)
			pools := postgres.NewPools(primary, standby, replay)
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
			replay.Observe(tt.replayed, tt.replayed)
			pools := postgres.NewPools(primary, standby, replay)
			if got := pools.Pick(tt.target, need); got != tt.want {
				t.Errorf("Pick() chose the wrong pool, want primary=%v", tt.want == primary)
			}
		})
	}
}

func TestPickPermissionOnlyWithoutAStandby(t *testing.T) {
	primary := lazyPool(t, unreachable)
	pools := postgres.NewPools(primary, nil, nil)
	if got := pools.Pick(postgres.ReadStandbyPermissionOnly, postgres.Positions{}); got != primary {
		t.Error("without a standby the primary is used")
	}
}

func TestProbeStandbyUnreachable(t *testing.T) {
	primary := dbtest.New(t)
	standby := lazyPool(t, unreachable)
	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	replay.Observe(300, 300)
	pools := postgres.NewPools(primary, standby, replay)

	if err := pools.Probe(t.Context()); err == nil {
		t.Fatal("Probe() error = nil, want an error")
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got != primary {
		t.Error("an unreachable standby must use the primary")
	}
}

func TestProbeDiscardsAPromotedStandby(t *testing.T) {
	primary := dbtest.New(t)
	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	replay.Observe(300, 300)
	// A server that is not in recovery stands for a promoted standby.
	pools := postgres.NewPools(primary, primary, replay)

	if err := pools.Probe(t.Context()); err == nil {
		t.Fatal("Probe() error = nil, want an error for a server not in recovery")
	}
	if got := pools.Pick(postgres.ReadStandby, postgres.Positions{}); got != primary {
		t.Error("a promoted standby must not be used until it is read again")
	}
}

func TestProbePrimaryUnreachable(t *testing.T) {
	primary := lazyPool(t, unreachable)
	standby := lazyPool(t, unreachable)
	c := &clock{now: time.Unix(1000, 0)}
	replay := postgres.NewReplay(maxLag, c.Now)
	pools := postgres.NewPools(primary, standby, replay)
	if err := pools.Probe(t.Context()); err == nil {
		t.Fatal("Probe() error = nil, want an error")
	}
}
