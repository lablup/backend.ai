package datasourcestore_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/datasourceplugin/datasourceplugintest"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
	"github.com/lablup/backend.ai/internal/store/api/datasource/datasourcestoretest"
)

const rounds = 10

// lockWaitLimit ends a test of concurrent writes whose interleaving does not come about.
const lockWaitLimit = 30 * time.Second

const defaults = `SELECT count(*) FROM data_sources WHERE is_default`

// atOnce runs the functions at the same time and returns their errors in order.
func atOnce(fs ...func() error) []error {
	errs := make([]error, len(fs))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, f := range fs {
		wg.Go(func() {
			<-start
			errs[i] = f()
		})
	}
	close(start)
	wg.Wait()
	return errs
}

func isKind(err error, kind errcode.Kind) bool {
	var e *errcode.Error
	return errors.As(err, &e) && e.Kind == kind
}

func TestAMoveAndACreationOfTheDefaultAtOnceLeaveOne(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	other := create(t, e, input("other", false))
	for i := range rounds {
		// Every second round starts with no default.
		if i%2 == 1 {
			if _, err := e.Pool.Exec(t.Context(), `UPDATE data_sources SET is_default = false`); err != nil {
				t.Fatal(err)
			}
		}
		errs := atOnce(
			func() error { _, err := e.Store.Update(e.Admin, other.ID, setDefault(true)); return err },
			func() error { _, err := e.Store.Create(e.Admin, input("new"+strconv.Itoa(i), true)); return err },
		)
		for _, err := range errs {
			if err != nil && !isKind(err, errcode.Conflict) {
				t.Fatalf("round %d: %v", i, err)
			}
		}
		if n := e.Count(t, defaults); n != 1 {
			t.Fatalf("round %d: %d defaults, want one", i, n)
		}
	}
}

func TestAMoveAndAPurgeAtOnce(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	create(t, e, input("default", true))
	for i := range rounds {
		v := create(t, e, input("v"+strconv.Itoa(i), false))
		errs := atOnce(
			func() error { _, err := e.Store.Update(e.Admin, v.ID, setDefault(true)); return err },
			func() error { _, err := e.Store.Purge(e.Admin, v.ID); return err },
		)
		moved, purged := errs[0], errs[1]
		switch {
		case moved == nil && isKind(purged, errcode.Conflict):
		case purged == nil && isKind(moved, errcode.NotFound):
		default:
			t.Fatalf("round %d: move = %v, purge = %v", i, moved, purged)
		}
		if n := e.Count(t, defaults); n != 1 {
			t.Fatalf("round %d: %d defaults, want one", i, n)
		}
	}
}

func TestALinkAndAPurgeAtOnce(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	agent := e.Agent(t)
	for i := range rounds {
		v := create(t, e, input("v"+strconv.Itoa(i), false))
		errs := atOnce(
			func() error {
				_, err := e.Store.Link(e.Admin, datasource.AgentPair{DataSourceID: v.ID, AgentID: agent})
				return err
			},
			func() error { _, err := e.Store.Purge(e.Admin, v.ID); return err },
		)
		linked, purged := errs[0], errs[1]
		switch {
		case linked == nil && isKind(purged, errcode.Conflict):
		case purged == nil && isKind(linked, errcode.NotFound):
		default:
			t.Fatalf("round %d: link = %v, purge = %v", i, linked, purged)
		}
	}
}

// bulk links the pairs and fails on an error, a failed pair or an answer out of order.
func bulk(e *datasourcestoretest.Env, pairs []datasource.AgentPair) func() error {
	return func() error {
		res, err := e.Store.PartialBulkLink(e.Admin, pairs)
		if err != nil {
			return err
		}
		if len(res.Failed) > 0 {
			return res.Failed[0].Err
		}
		for i, l := range res.Successes {
			if l.AgentPair != pairs[i] {
				return errors.New("the answer is not in the order given")
			}
		}
		return nil
	}
}

func TestBulkLinksAtOnceWithAMoveAndInReverseOrder(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	// Two data sources for each signal. No plugin of logs exists, so the rows of the log
	// signal are inserted.
	if _, err := e.Pool.Exec(t.Context(), `INSERT INTO data_sources (name, signal, kind) VALUES ('l1', 'log', 'prometheus'), ('l2', 'log', 'prometheus')`); err != nil {
		t.Fatal(err)
	}
	a, b := create(t, e, input("a", true)), create(t, e, input("b", false))
	page, err := e.Store.GlobalSearch(e.Admin, datasource.SearchInput{Filter: datasource.Filter{IsDefault: new(false)}})
	if err != nil {
		t.Fatal(err)
	}
	sources := []datasourceentity.DataSourceID{a.ID}
	for _, v := range page.Items {
		sources = append(sources, v.ID)
	}
	var pairs []datasource.AgentPair
	for range 3 {
		agent := e.Agent(t)
		for _, id := range sources {
			pairs = append(pairs, datasource.AgentPair{DataSourceID: id, AgentID: agent})
		}
	}
	reversed := slices.Clone(pairs)
	slices.Reverse(reversed)
	for i := range rounds {
		next := a.ID
		if i%2 == 0 {
			next = b.ID
		}
		errs := atOnce(
			bulk(e, pairs), bulk(e, reversed),
			func() error { _, err := e.Store.Update(e.Admin, next, setDefault(true)); return err },
		)
		if err := errors.Join(errs...); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
	}
}

// Two bulk requests name different pairs of the same two agents. The test transaction holds the
// rows of one agent until both requests wait, so the interleaving is the same in every run.
func TestBulkLinkChangesOfDifferentPairsAtOnce(t *testing.T) {
	e := datasourcestoretest.New(t, dbtest.New(t), datasourceplugintest.Kinds(t))
	// Two signals, so an agent can have a link to both data sources.
	var logs datasourceentity.DataSourceID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO data_sources (name, signal, kind) VALUES ('l', 'log', 'prometheus') RETURNING id`).Scan(&logs); err != nil {
		t.Fatal(err)
	}
	sources := []datasourceentity.DataSourceID{create(t, e, input("m", true)).ID, logs}
	slices.SortFunc(sources, func(a, b datasourceentity.DataSourceID) int { return strings.Compare(a.String(), b.String()) })
	agents := []entity.AgentID{e.Agent(t), e.Agent(t)}
	slices.SortFunc(agents, func(a, b entity.AgentID) int { return strings.Compare(a.String(), b.String()) })
	pair := func(s, a int) datasource.AgentPair {
		return datasource.AgentPair{DataSourceID: sources[s], AgentID: agents[a]}
	}
	first := []datasource.AgentPair{pair(0, 1), pair(1, 0)}
	second := []datasource.AgentPair{pair(0, 0), pair(1, 1)}

	limit, cancel := context.WithTimeout(t.Context(), lockWaitLimit)
	defer cancel()
	admin, cancelAdmin := context.WithTimeout(e.Admin, lockWaitLimit)
	defer cancelAdmin()

	for _, step := range []struct {
		name, held string
		change     func(context.Context, []datasource.AgentPair) (datasourcestore.AgentLinkResults, error)
	}{
		{"link", `SELECT 1 FROM agents WHERE id = $1 FOR UPDATE`, e.Store.PartialBulkLink},
		{"unlink", `SELECT 1 FROM agent_data_sources WHERE agent_id = $1 FOR UPDATE`, e.Store.PartialBulkUnlink},
	} {
		tx, err := e.Pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, err := tx.Exec(t.Context(), step.held, agents[1]); err != nil {
			t.Fatal(err)
		}
		var errs [2]error
		var wg sync.WaitGroup
		for i, pairs := range [][]datasource.AgentPair{first, second} {
			wg.Go(func() {
				res, err := step.change(admin, pairs)
				if err == nil && len(res.Failed) > 0 {
					err = res.Failed[0].Err
				}
				errs[i] = err
			})
			waitForLockWaits(limit, t, e, i+1)
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if err := errors.Join(errs[:]...); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}
}

// waitForLockWaits returns when n backends of the database wait on a lock.
func waitForLockWaits(ctx context.Context, t *testing.T, e *datasourcestoretest.Env, n int) {
	t.Helper()
	for waiting := 0; waiting < n; {
		err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		if err != nil {
			t.Fatalf("waiting for %d lock waits: %v", n, err)
		}
	}
}
