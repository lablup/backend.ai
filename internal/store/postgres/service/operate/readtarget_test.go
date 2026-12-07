package operate_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

const standbyName = "standby-test"

// standbyHarness is a harness whose Pools has a standby: a second pool on the same
// database that names itself in application_name. The replay record says the standby
// replayed the position 100.
func standbyHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	standby := standbyPool(t, h)
	replay := postgres.NewReplay(time.Hour, nil)
	replay.Observe(100, 0)
	h.env.Pools = postgres.NewPools(h.pool, standby, replay, standbyName)
	return h
}

func standbyPool(t *testing.T, h *harness) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(dbtest.URL(t, h.pool))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = standbyName
	standby, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(standby.Close)
	return standby
}

// where is the server and the transaction a body ran in.
type where struct {
	standby  bool
	readOnly bool
	isolated string
}

func whereAmI(ctx context.Context, tx pgx.Tx) (where, error) {
	var app, ro, iso string
	err := tx.QueryRow(ctx, `SELECT current_setting('application_name'), current_setting('transaction_read_only'), current_setting('transaction_isolation')`).Scan(&app, &ro, &iso)
	return where{standby: app == standbyName, readOnly: ro == "on", isolated: iso}, err
}

func withPositions(ctx context.Context, user, permission uint64) context.Context {
	return requestctx.WithWritePositions(ctx, requestctx.WritePositions{User: user, Permission: permission})
}

type readRunner struct {
	name string
	run  func(h *harness, ctx context.Context, target postgres.ReadTarget) (where, error)
}

func readRunners() []readRunner {
	id := newID()
	return []readRunner{
		{"ReadSingle", func(h *harness, ctx context.Context, target postgres.ReadTarget) (where, error) {
			return operate.ReadSingle(ctx, h.env, operate.SingleCall[entity.DomainID, where]{Op: rbac.SingleOp{Operation: op()}, ID: id, Read: target, Body: whereAmI})
		}},
		{"ReadGlobal", func(h *harness, ctx context.Context, target postgres.ReadTarget) (where, error) {
			return operate.ReadGlobal(ctx, h.env, operate.GlobalReadCall[where]{Op: rbac.GlobalOp{Operation: op()}, Read: target, Body: whereAmI})
		}},
		{"ReadPublic", func(h *harness, ctx context.Context, target postgres.ReadTarget) (where, error) {
			return operate.ReadPublic(ctx, h.env, operate.PublicReadCall[where]{Op: rbac.PublicOp{Operation: op()}, Read: target, Body: whereAmI})
		}},
		{"Lookup", func(h *harness, ctx context.Context, target postgres.ReadTarget) (where, error) {
			return operate.Lookup(ctx, h.env, operate.LookupCall[entity.DomainID, where]{
				Op:   rbac.SingleOp{Operation: op()},
				Read: target,
				Find: func(context.Context, pgx.Tx) (entity.DomainID, error) { return id, nil },
				Body: func(ctx context.Context, tx pgx.Tx, _ entity.DomainID) (where, error) { return whereAmI(ctx, tx) },
			})
		}},
		{"LookupBulk", func(h *harness, ctx context.Context, target postgres.ReadTarget) (where, error) {
			return operate.LookupBulk(ctx, h.env, operate.LookupBulkCall[entity.DomainID, where]{
				Op:   rbac.BulkOp{Operation: op()},
				Read: target,
				Find: func(context.Context, pgx.Tx) ([]entity.DomainID, error) { return []entity.DomainID{id}, nil },
				Body: func(ctx context.Context, tx pgx.Tx, _ []entity.DomainID) (where, error) { return whereAmI(ctx, tx) },
			})
		}},
		{"ReadBulk", func(h *harness, ctx context.Context, target postgres.ReadTarget) (where, error) {
			res, err := operate.ReadBulk(ctx, h.env, operate.BulkReadCall[entity.DomainID, where]{
				Op:    rbac.BulkOp{Operation: op()},
				Read:  target,
				IDs:   []entity.DomainID{id},
				Apply: func(ctx context.Context, tx pgx.Tx, _ entity.DomainID) (where, error) { return whereAmI(ctx, tx) },
			})
			if err != nil || len(res.Successes) != 1 {
				return where{}, err
			}
			return res.Successes[0], nil
		}},
	}
}

func TestReadRunsOnThePoolOfItsTarget(t *testing.T) {
	cases := []struct {
		name        string
		target      postgres.ReadTarget
		ctx         func(context.Context) context.Context
		wantStandby bool
	}{
		{"primary target", postgres.ReadPrimary, func(c context.Context) context.Context { return withPositions(c, 50, 50) }, false},
		{"standby that replayed both positions", postgres.ReadStandby, func(c context.Context) context.Context { return withPositions(c, 100, 90) }, true},
		{"standby behind the user position", postgres.ReadStandby, func(c context.Context) context.Context { return withPositions(c, 101, 90) }, false},
		{"standby behind the permission position", postgres.ReadStandby, func(c context.Context) context.Context { return withPositions(c, 90, 101) }, false},
		{"standby with no positions in the context", postgres.ReadStandby, func(c context.Context) context.Context { return c }, false},
		{"permission only ignores the user position", postgres.ReadStandbyPermissionOnly, func(c context.Context) context.Context { return withPositions(c, 500, 100) }, true},
		{"permission only behind the permission position", postgres.ReadStandbyPermissionOnly, func(c context.Context) context.Context { return withPositions(c, 0, 101) }, false},
		{"permission only with no positions", postgres.ReadStandbyPermissionOnly, func(c context.Context) context.Context { return c }, false},
	}
	for _, rr := range readRunners() {
		for _, c := range cases {
			t.Run(rr.name+"/"+c.name, func(t *testing.T) {
				h := standbyHarness(t)
				got, err := rr.run(h, c.ctx(ctxOf(rbac.Superadmin)), c.target)
				if err != nil {
					t.Fatal(err)
				}
				if got.standby != c.wantStandby {
					t.Errorf("ran on the standby = %v, want %v", got.standby, c.wantStandby)
				}
				if !got.readOnly || got.isolated != "repeatable read" {
					t.Errorf("transaction = %+v, want a repeatable read read-only transaction", got)
				}
			})
		}
	}
}

func TestReadUsesThePrimaryWhenTheStandbyIsNotUsable(t *testing.T) {
	h := newHarness(t)
	h.env.Pools = postgres.NewPools(h.pool, standbyPool(t, h), postgres.NewReplay(time.Hour, nil), standbyName)
	got, err := operate.ReadGlobal(withPositions(ctxOf(rbac.Superadmin), 0, 0), h.env, operate.GlobalReadCall[where]{
		Op: rbac.GlobalOp{Operation: op()}, Read: postgres.ReadStandby, Body: whereAmI,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.standby {
		t.Error("a standby that no probe observed was used")
	}
}

func TestAWriteRunsOnThePrimary(t *testing.T) {
	h := standbyHarness(t)
	got, err := operate.Single(withPositions(ctxOf(rbac.Superadmin), 0, 0), h.env, operate.SingleCall[entity.DomainID, where]{
		Op: rbac.SingleOp{Operation: op()}, ID: newID(), Read: postgres.ReadStandby, Body: whereAmI,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.standby || got.readOnly {
		t.Errorf("a write ran as %+v, want the primary in a read-write transaction", got)
	}
}

func TestReadBulk(t *testing.T) {
	read := func(h *harness, ctx context.Context, ids []entity.DomainID) (res string, err error) {
		out, err := operate.ReadBulk(ctx, h.env, operate.BulkReadCall[entity.DomainID, entity.DomainID]{
			Op:  rbac.BulkOp{Operation: op()},
			IDs: ids,
			Apply: func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
				if id == ids[len(ids)-1] && len(ids) > 2 {
					return id, ErrBody
				}
				return id, nil
			},
		})
		if err != nil {
			return "", err
		}
		return string(rune('0'+len(out.Successes))) + "/" + string(rune('0'+len(out.Failed))), nil
	}
	t.Run("a denied id and a failed read are failures and the others are read", func(t *testing.T) {
		h := newHarness(t)
		a, b, c := newID(), newID(), newID()
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		h.grants.owned[c.Runtime()] = rbac.PermissionUpdate
		got, err := read(h, ctxOf(rbac.User), []entity.DomainID{a, b, c})
		if err != nil || got != "1/2" {
			t.Fatalf("got %q, %v; want one read, one refusal and one failed read", got, err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("no id is invalid", func(t *testing.T) {
		h := newHarness(t)
		_, err := read(h, ctxOf(rbac.Superadmin), nil)
		wantCode(t, err, "domain_update_bad-request")
	})
	t.Run("an id named twice is invalid", func(t *testing.T) {
		h := newHarness(t)
		a := newID()
		_, err := read(h, ctxOf(rbac.Superadmin), []entity.DomainID{a, a})
		wantCode(t, err, "domain_update_bad-request")
	})
	t.Run("no principal is unauthorized", func(t *testing.T) {
		h := newHarness(t)
		_, err := read(h, requestOnly(), []entity.DomainID{newID()})
		wantCode(t, err, "domain_update_unauthorized")
	})
}
