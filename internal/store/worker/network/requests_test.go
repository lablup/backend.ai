package workernetwork_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	workernetwork "github.com/lablup/backend.ai/internal/store/worker/network"
)

func addNetwork(t *testing.T, pool *pgxpool.Pool, state string, desired *string) entity.NetworkID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO networks (id, name, driver, project_id, state, desired_state, state_changed_at)
			VALUES ($1, $2, 'bridge', $3, $4, $5, now())`, id, "net-"+id.String(), uuid.Must(uuid.NewV7()), state, desired)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.NetworkKind](id)
}

func newStore(t *testing.T) (*workernetwork.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	s, err := workernetwork.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func TestRequestsCarryTheNetworkAndOnlyTheCreateRegistersItsRuntimeObject(t *testing.T) {
	s, pool := newStore(t)
	id := addNetwork(t, pool, "creating", nil)
	objects := func() int {
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_objects WHERE external_kind = 'network' AND external_id = $1`, id.UUID().String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	reqs, err := s.Requests(t.Context(), []entity.NetworkID{id}, false)
	if err != nil || len(reqs) != 1 || reqs[0].ID != id || reqs[0].Driver != "bridge" || reqs[0].Name != "net-"+id.UUID().String() {
		t.Fatalf("Requests = %+v, %v", reqs, err)
	}
	if reqs[0].AllowedScope != network.AllowedIsolated || reqs[0].ProjectID.IsZero() {
		t.Fatalf("Request = %+v, want the default scope and the project", reqs[0])
	}
	if _, err := pool.Exec(t.Context(), `UPDATE networks SET allowed_scope = 'project' WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	if reqs, err = s.Requests(t.Context(), []entity.NetworkID{id}, false); err != nil || len(reqs) != 1 || reqs[0].AllowedScope != network.AllowedProject {
		t.Fatalf("Requests after the scope changed = %+v, %v, want project", reqs, err)
	}
	if objects() != 0 {
		t.Fatal("a read without register stored a runtime object")
	}
	if _, err := s.Requests(t.Context(), []entity.NetworkID{id}, true); err != nil {
		t.Fatal(err)
	}
	if objects() != 1 {
		t.Fatal("the create did not register the runtime object")
	}
	var age float64
	err = pool.QueryRow(t.Context(), `SELECT extract(epoch FROM now() - to_timestamp(('x' || substr(replace(id::text, '-', ''), 1, 12))::bit(48)::bigint / 1000.0))
		FROM runtime_objects WHERE external_kind = 'network' AND external_id = $1`, id.UUID().String()).Scan(&age)
	if err != nil || age < -5 || age > 5 {
		t.Fatalf("the time of the object id is %.1fs before now (%v), want within a few seconds: the timeout reads it", age, err)
	}
}

func TestRepairCandidatesAreTheReadyNetworksThatNoPurgeEnds(t *testing.T) {
	s, pool := newStore(t)
	purged := "purged"
	ready := addNetwork(t, pool, "ready", nil)
	endingReady := addNetwork(t, pool, "ready", &purged)
	creating := addNetwork(t, pool, "creating", nil)
	scan := network.ActionScan{Scan: network.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10}, Phase: network.PhaseRepairObject}
	got, err := s.ActionCandidates(t.Context(), scan)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != ready {
		t.Fatalf("candidates = %v, want only %s (not %s that ends, nor %s that is creating)", got, ready, endingReady, creating)
	}
	scan.Skip = []entity.NetworkID{ready}
	if got, err := s.ActionCandidates(t.Context(), scan); err != nil || len(got) != 0 {
		t.Fatalf("candidates with the network skipped = %v, %v, want none", got, err)
	}
}
