package workernetwork_test

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

const (
	testTimeout = 10 * time.Minute
	idMillis    = 6
)

// object is the runtime object of a network: its age and its observed state.
type object struct {
	id       entity.NetworkID
	age      time.Duration
	observed *string
}

// addObject registers the runtime object of the network, as the first create attempt does, with an
// id whose timestamp is age ago, and sets its observed state.
func addObject(t *testing.T, pool *pgxpool.Pool, o object) {
	t.Helper()
	id, age, observed := o.id, o.age, o.observed
	oid := uuid.Must(uuid.NewV7())
	var ms [8]byte
	binary.BigEndian.PutUint64(ms[:], uint64(time.Now().Add(-age).UnixMilli()))
	copy(oid[:idMillis], ms[8-idMillis:])
	_, err := pool.Exec(t.Context(), `INSERT INTO runtime_objects (id, external_kind, external_id, target_type, target_id, observed_state)
		VALUES ($1, 'network', $2, 'network', $3, $4)`, oid, id.UUID().String(), id.UUID(), observed)
	if err != nil {
		t.Fatal(err)
	}
}

func timeoutTransition(t *testing.T) network.Transition {
	t.Helper()
	for _, tr := range network.Transitions() {
		if tr.Phase == network.PhaseTimeout {
			return tr
		}
	}
	t.Fatal("no timeout transition")
	return network.Transition{}
}

func str(s string) *string { return &s }

func TestTimedOutCandidatesAndAppliesCountFromTheFirstCreateAttempt(t *testing.T) {
	s, pool := newStore(t)
	tr := timeoutTransition(t)
	late := addNetwork(t, pool, "creating", nil)
	addObject(t, pool, object{id: late, age: 2 * testTimeout, observed: nil})
	fresh := addNetwork(t, pool, "creating", nil)
	addObject(t, pool, object{id: fresh, age: time.Minute, observed: nil})
	noObject := addNetwork(t, pool, "creating", nil)
	created := addNetwork(t, pool, "creating", nil)
	addObject(t, pool, object{id: created, age: 2 * testTimeout, observed: str("created")})
	failed := addNetwork(t, pool, "creating", nil)
	addObject(t, pool, object{id: failed, age: 2 * testTimeout, observed: str("failed")})
	purged := str("purged")
	ending := addNetwork(t, pool, "creating", purged)
	addObject(t, pool, object{id: ending, age: 2 * testTimeout, observed: nil})
	ready := addNetwork(t, pool, "ready", nil)
	addObject(t, pool, object{id: ready, age: 2 * testTimeout, observed: nil})

	got, err := s.Candidates(t.Context(), tr, network.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, CreateTimeout: testTimeout})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != late {
		t.Fatalf("candidates = %v, want only %s: not %s (recent), %s (no object: the worker was down or not loaded), %s and %s (reported), %s (ending), %s (ready)",
			got, late, fresh, noObject, created, failed, ending, ready)
	}
	short, err := s.Candidates(t.Context(), tr, network.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, CreateTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if len(short) != 2 {
		t.Fatalf("candidates with a short timeout = %v, want the late and the recent network", short)
	}

	all := []entity.NetworkID{late, fresh, noObject, created, failed}
	out, err := s.Apply(workerCtx(t), tr, all, testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Moved) != 1 || out.Moved[0] != late {
		t.Fatalf("moved = %v, want only %s", out.Moved, late)
	}
	var state string
	if err := pool.QueryRow(t.Context(), `SELECT state FROM networks WHERE id = $1`, late.UUID()).Scan(&state); err != nil || state != "failed" {
		t.Fatalf("state = %q, %v, want failed", state, err)
	}
	var phase, code, result, from, to string
	err = pool.QueryRow(t.Context(), `SELECT phase, error_code, result, from_state, to_state FROM transition_history
		WHERE target_id = $1 AND category = 'state'`, late.UUID()).Scan(&phase, &code, &result, &from, &to)
	if err != nil {
		t.Fatal(err)
	}
	if phase != network.PhaseTimeout || code != network.CodeCreateTimeout || result != "failure" || from != "creating" || to != "failed" {
		t.Fatalf("history = %s %s %s %s>%s, want timeout create_timeout failure creating>failed", phase, code, result, from, to)
	}
	var stateFresh string
	if err := pool.QueryRow(t.Context(), `SELECT state FROM networks WHERE id = $1`, fresh.UUID()).Scan(&stateFresh); err != nil || stateFresh != "creating" {
		t.Fatalf("a recent network moved: %q, %v", stateFresh, err)
	}
}

func TestRecordAnswersRecordsTheCodeOfAFailureAndDefaultsIt(t *testing.T) {
	s, pool := newStore(t)
	coded := addNetwork(t, pool, "ready", nil)
	plain := addNetwork(t, pool, "ready", nil)
	out, err := s.RecordAnswers(workerCtx(t), network.Answers{
		Phase: network.PhaseRepairObject, State: network.StateReady, IDs: []entity.NetworkID{coded, plain},
		List: []network.Answer{{ID: coded, Err: "rejected", Code: "bad_driver"}, {ID: plain, Err: "unreachable"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Retry) != 2 {
		t.Fatalf("retry = %v, want both networks", out.Retry)
	}
	for id, want := range map[entity.NetworkID]string{coded: "bad_driver", plain: "runtime_unavailable"} {
		var code, result, phase string
		err := pool.QueryRow(t.Context(), `SELECT error_code, result, phase FROM transition_history WHERE target_id = $1`, id.UUID()).Scan(&code, &result, &phase)
		if err != nil {
			t.Fatal(err)
		}
		if code != want || result != "failure" || phase != network.PhaseRepairObject {
			t.Fatalf("history of %s = %s %s %s, want %s failure %s", id, code, result, phase, want, network.PhaseRepairObject)
		}
	}
	var state string
	if err := pool.QueryRow(t.Context(), `SELECT state FROM networks WHERE id = $1`, coded.UUID()).Scan(&state); err != nil || state != "ready" {
		t.Fatalf("state = %q, %v, want ready", state, err)
	}
}

// workerCtx is the context of a write of the worker: a state change records its history under the
// actor.
func workerCtx(t *testing.T) context.Context {
	t.Helper()
	return requestctx.WithActor(t.Context(), requestctx.WorkerActor())
}
