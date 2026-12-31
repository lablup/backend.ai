package ingressclaim_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// sessionInput is an HTTP app of a new session in the group, named name.
func (e *env) sessionInput(group entity.RuntimeID, name string) ingressclaim.Input {
	e.t.Helper()
	app := "jupyter"
	return ingressclaim.Input{
		Target: e.target(entity.SessionKind{}.Type()), Group: group, Protocol: ingressclaim.ProtocolHTTP,
		AppName: &app, Subdomain: &name,
	}
}

// end moves the session to the state and releases its frontends, as the worker does.
func (e *env) end(tx pgx.Tx, session entity.RuntimeID, state string) error {
	ctx := requestctx.WithActor(e.t.Context(), requestctx.WorkerActor())
	if _, err := tx.Exec(ctx, `UPDATE sessions SET state = $2, terminated_at = now() WHERE id = $1`, session.UUID, state); err != nil {
		return err
	}
	return e.writer.ReleaseSessionFrontends(ctx, tx, []entity.SessionID{entity.NewID[entity.SessionKind](session.UUID)})
}

func (e *env) release(session entity.RuntimeID, state string) error {
	e.t.Helper()
	return dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error { return e.end(tx, session, state) })
}

// purges counts the history rows of the purge requests and of the completed purges of the
// ingresses.
func (e *env) purges() (requested, completed int) {
	e.t.Helper()
	requested = e.count(`SELECT count(*) FROM transition_history WHERE target_type = 'ingress'
		AND category = 'desired_state' AND to_state = 'purged'`)
	completed = e.count(`SELECT count(*) FROM transition_history WHERE target_type = 'ingress'
		AND category = 'state' AND from_state = 'purging' AND to_state = 'purged'`)
	return requested, completed
}

// written registers an external object for the frontend, as its writer does.
func (e *env) written(frontend uuid.UUID) {
	e.t.Helper()
	e.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id)
		VALUES ('httproute', $1::text, 'ingress_frontend', $1::uuid)`, frontend)
}

func TestReleaseSessionFrontends(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn := e.group("web"), e.group("vpn")
	// An unwritten frontend that moved holds both addresses and a token.
	unwritten := e.sessionInput(web, "app")
	gone := e.frontend(unwritten, vpn)
	if err := e.regroup(gone); err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at) VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), sha256('t'), now())`, gone.Frontend)
	// A written one, a releasing one and one of another session.
	kept := unwritten
	other := "other"
	kept.Subdomain, kept.AppName = &other, &other
	writtenID, err := e.create(kept)
	if err != nil {
		t.Fatal(err)
	}
	e.written(writtenID)
	leaving := kept
	third := "third"
	leaving.Subdomain, leaving.AppName = &third, &third
	releasingID, err := e.create(leaving)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE ingress_frontends SET state = 'releasing', changed_at = now() - interval '1 hour' WHERE id = $1`, releasingID)
	elsewhere, err := e.create(e.sessionInput(web, "elsewhere"))
	if err != nil {
		t.Fatal(err)
	}

	if err := e.release(unwritten.Target, "terminated"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM ingress_frontends WHERE id = $1`, gone.Frontend); n != 0 || len(e.held(gone.Frontend)) != 0 {
		t.Fatalf("unwritten frontend = %d rows and held %v, want none", n, e.held(gone.Frontend))
	}
	if n := e.count(`SELECT count(*) FROM ingress_access_tokens`); n != 0 {
		t.Fatalf("tokens = %d, want none", n)
	}
	if n := e.count(`SELECT count(*) FROM ingress_backends WHERE entity_id = $1 AND app_name = 'jupyter'`, unwritten.Target.UUID); n != 0 {
		t.Fatalf("backend of the deleted frontend = %d, want none", n)
	}
	// The ingress of the deleted backend went with its node, and the other three stay.
	if ingresses, nodes := e.ingresses(); ingresses != 3 || nodes != 3 {
		t.Fatalf("ingresses = %d and nodes %d, want 3 of each", ingresses, nodes)
	}
	if got := e.address(writtenID).state; got != "releasing" || len(e.held(writtenID)) != 2 {
		t.Fatalf("written frontend = %s holding %v, want releasing with its address", got, e.held(writtenID))
	}
	if n := e.count(`SELECT count(*) FROM ingress_frontends WHERE id = $1 AND changed_at < now() - interval '59 minutes'`, releasingID); n != 1 {
		t.Fatal("the releasing frontend changed")
	}
	if got := e.address(elsewhere).state; got != "pending" {
		t.Fatalf("frontend of another session = %s, want pending", got)
	}
	// Every ingress of the ended session is wanted purged, and the one with no frontend is gone.
	wantPurges := func(when string) {
		t.Helper()
		if requested, completed := e.purges(); requested != 3 || completed != 1 {
			t.Fatalf("%s: %d purges requested and %d completed, want 3 and 1", when, requested, completed)
		}
		if n := e.count(`SELECT count(*) FROM ingresses WHERE desired_state = 'purged' AND entity_id = $1`, unwritten.Target.UUID); n != 2 {
			t.Fatalf("%s: ingresses wanted purged = %d, want 2", when, n)
		}
		if n := e.count(`SELECT count(*) FROM ingresses WHERE desired_state IS NOT NULL AND entity_id <> $1`, unwritten.Target.UUID); n != 0 {
			t.Fatalf("%s: ingresses of another session wanted purged = %d, want none", when, n)
		}
	}
	wantPurges("end")
	if err := e.release(unwritten.Target, "terminated"); err != nil {
		t.Fatal(err)
	}
	wantPurges("end again")
	if _, err := e.create(e.sessionInput(web, "app")); err != nil {
		t.Fatalf("the name again = %v", err)
	}
}

func TestCreateOnAnEndedSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web := e.group("web")
	for _, state := range []string{"terminated", "cancelled"} {
		in := e.sessionInput(web, state)
		if err := e.release(in.Target, state); err != nil {
			t.Fatal(err)
		}
		if _, err := e.create(in); !errors.Is(err, errcode.Conflict) {
			t.Fatalf("create on a %s session = %v, want conflict", state, err)
		}
	}
}

// The end of a session and the creation of a frontend of it wait for each other, and no
// frontend is left on the ended session either way.
func TestCreateOverlappingTheEndOfTheSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web := e.group("web")
	ending := e.sessionInput(web, "first")
	err := e.race(race{
		first:  func(tx pgx.Tx) error { return e.end(tx, ending.Target, "terminated") },
		second: func() error { _, err := e.create(ending); return err },
	})
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("create after the end = %v, want conflict", err)
	}
	creating := e.sessionInput(web, "second")
	err = e.race(race{
		first: func(tx pgx.Tx) error {
			_, err := e.writer.Create(t.Context(), tx, creating)
			return err
		},
		second: func() error { return e.release(creating.Target, "terminated") },
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := e.rows(); n != 0 {
		t.Fatalf("rows = %d, want none", n)
	}
}

// The release waits for a writer of a group before it locks the frontends, so the writer
// updates the frontends of the group with no deadlock.
func TestReleaseWaitsForTheGroup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web := e.group("web")
	in := e.sessionInput(web, "app")
	if _, err := e.create(in); err != nil {
		t.Fatal(err)
	}
	run := func(sql string) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), sql, web.UUID)
			return err
		}
	}
	err := e.race(race{
		first:  run(`SELECT 1 FROM ingress_gateway_groups WHERE id = $1 FOR UPDATE`),
		second: func() error { return e.release(in.Target, "terminated") },
		then:   run(`UPDATE ingress_frontends SET changed_at = now() WHERE ingress_gateway_group_id = $1`),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// An ingress left with no address stays while its session runs and goes when the session ends.
func TestTheEndOfASessionTakesAnIngressWithNoAddress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	in := e.sessionInput(e.group("web"), "bare")
	id, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, id)
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		_, err := e.writer.RemoveReleased(t.Context(), tx, id, running{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if rows, nodes := e.ingresses(); rows != 1 || nodes != 1 {
		t.Fatalf("%d ingresses and %d nodes of a running session, want 1 and 1", rows, nodes)
	}

	if err := e.release(in.Target, "terminated"); err != nil {
		t.Fatal(err)
	}
	if rows, nodes := e.ingresses(); rows != 0 || nodes != 0 {
		t.Errorf("%d ingresses and %d nodes of an ended session, want none", rows, nodes)
	}
}

// running judges every target as not ended.
type running struct{}

func (running) Ended(entity.Type, string) bool { return false }
