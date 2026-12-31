package historyimport_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	workerhistoryimport "github.com/lablup/backend.ai/internal/store/worker/historyimport"
	"github.com/lablup/backend.ai/internal/worker/historyimport"
)

// crashing is the store of the copy that fails the save after the first n.
type crashing struct {
	*workerhistoryimport.Store
	left int
}

func (c *crashing) Save(ctx context.Context, s history.Source, b workerhistoryimport.Batch) error {
	if c.left == 0 {
		return crash{}
	}
	c.left--
	return c.Store.Save(ctx, s, b)
}

func seedSessions(t *testing.T, pool *pgxpool.Pool, session uuid.UUID, n int) {
	t.Helper()
	for i := range n {
		at := time.Now().Add(-time.Duration(i+1) * time.Hour)
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO session_scheduling_history (session_id, phase, from_status, to_status, result, message, attempts, created_at, updated_at)
			 VALUES ($1, 'p', 'PENDING', 'SCHEDULED', 'SUCCESS', '', 1, $2, $2)`, session, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO session_scheduling_history (session_id, phase, from_status, to_status, result, message, attempts, created_at, updated_at)
		 VALUES ($1, 'p', 'PENDING', 'ERROR', 'SUCCESS', '', 1, now(), now())`, session); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, session uuid.UUID) (total, distinct int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(),
		`SELECT count(*), count(DISTINCT (created_at, id)) FROM transition_history WHERE target_id = $1`, session).Scan(&total, &distinct); err != nil {
		t.Fatal(err)
	}
	return total, distinct
}

// The copy that stops after two batches goes on after them when the worker starts again, and no
// row is copied twice.
func TestTheCopyResumesAfterARestartWithoutRepeatingARow(t *testing.T) {
	pool := migrationtest.New(t)
	store, err := workerhistoryimport.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	session := uuid.Must(uuid.NewV7())
	seedSessions(t, pool, session, 25)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := historyimport.Options{Batch: 10}

	first, err := historyimport.New(&crashing{Store: store, left: 2}, opts, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Run(t.Context()); err == nil {
		t.Fatal("the first run did not stop")
	}
	// The newest row of the source is the one the copy skips (a change to ERROR), so two
	// batches of 10 rows copy 19.
	if total, _ := count(t, pool, session); total != 19 {
		t.Fatalf("rows after the crash = %d, want 19", total)
	}
	pos, err := store.Position(t.Context(), history.SourceSession)
	if err != nil || pos.CreatedAt.IsZero() || pos.Completed {
		t.Fatalf("position = %+v, %v", pos, err)
	}

	second, err := historyimport.New(store, opts, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	total, distinct := count(t, pool, session)
	if total != 25 || distinct != 25 {
		t.Errorf("rows = %d, distinct = %d; want 25 and 25", total, distinct)
	}
	pos, _ = store.Position(t.Context(), history.SourceSession)
	if !pos.Completed || pos.Skipped != 1 {
		t.Errorf("position = %+v, want completed with 1 skipped", pos)
	}

	// A run after the copy completed repeats no row.
	if err := second.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if total, _ := count(t, pool, session); total != 25 {
		t.Errorf("rows after a third run = %d, want 25", total)
	}
}

// searchAsSuperadmin is the history store's scoped search of the targets as a superadmin.
func searchAsSuperadmin(t *testing.T, pool *pgxpool.Pool, target history.Target) []history.Record {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := historystore.New(historystore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithActor(t.Context(), requestctx.UserActor(u, u))
	res, err := store.ScopedSearch(ctx, []history.Target{target}, history.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Items
}

// The copied rows come back through the scoped search of the history store, newest first, with
// the values of the old rows.
func TestTheCopiedRowsKeepTheirValues(t *testing.T) {
	pool := migrationtest.New(t)
	store, err := workerhistoryimport.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	session := uuid.Must(uuid.NewV7())
	seedSessions(t, pool, session, 3)
	i, err := historyimport.New(store, historyimport.Options{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := i.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := searchAsSuperadmin(t, pool, history.Target{Type: "session", ID: session})
	if len(got) != 3 {
		t.Fatalf("records = %d, want 3", len(got))
	}
	for n, r := range got {
		if r.TargetType != "session" || r.Category != history.CategoryState || r.FromState == nil || *r.FromState != "pending" ||
			r.ToState != "preparing" || r.ActorType != history.ActorWorker || r.Result != history.ResultSuccess {
			t.Errorf("record %d = %+v", n, r)
		}
		if n > 0 && r.CreatedAt.After(got[n-1].CreatedAt) {
			t.Errorf("record %d is newer than the one before it", n)
		}
	}
}

// Two workers that save the same batch leave one copy of its rows and count its skipped rows once.
func TestASecondSaveOfABatchChangesNothing(t *testing.T) {
	pool := migrationtest.New(t)
	store, err := workerhistoryimport.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	b := workerhistoryimport.Batch{Skipped: 2, Last: history.ImportPosition{CreatedAt: at, ID: uuid.Must(uuid.NewV7())}}
	for range 2 {
		if err := store.Save(t.Context(), history.SourceSession, b); err != nil {
			t.Fatal(err)
		}
	}
	pos, err := store.Position(t.Context(), history.SourceSession)
	if err != nil || pos.Skipped != 2 {
		t.Fatalf("position = %+v, %v; want 2 skipped", pos, err)
	}
}
