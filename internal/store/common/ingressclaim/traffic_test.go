package ingressclaim_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
)

// The release of the last pending frontend of a deployment records that its ratio stopped waiting,
// and a later release leaves that time.
func TestReleaseFrontendRecordsTheAppliedRatio(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	in := e.input(e.group("web"))
	first, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Group = e.group("vpn")
	second, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	e.writeRatio(in.Target.UUID)
	release := func(want string, frontend uuid.UUID) {
		t.Helper()
		if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
			return e.writer.ReleaseFrontend(t.Context(), tx, in.Target, frontend)
		}); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := e.pool.QueryRow(t.Context(), `SELECT CASE WHEN d.traffic_applied_at IS NULL THEN 'none'
			WHEN d.traffic_applied_at = (SELECT changed_at FROM ingress_frontends WHERE id = $2) THEN 'second'
			ELSE 'other' END FROM deployments d WHERE d.id = $1`, in.Target.UUID, second).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("applied time after a release = %s, want %s", got, want)
		}
	}
	release("none", first)
	release("second", second)

	// The removal of the released ones leaves the time.
	recorded := e.text(`SELECT traffic_applied_at::text FROM deployments WHERE id = $1`, in.Target.UUID)
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		for _, id := range []uuid.UUID{first, second} {
			if _, err := e.writer.RemoveReleased(t.Context(), tx, id); err != nil {
				return err
			}
		}
		return e.writer.RecordTrafficApplied(t.Context(), tx, in.Target.UUID)
	}); err != nil {
		t.Fatal(err)
	}
	if got := e.text(`SELECT traffic_applied_at::text FROM deployments WHERE id = $1`, in.Target.UUID); got != recorded {
		t.Fatalf("applied time after the removal = %s, want %s", got, recorded)
	}
}

// A frontend released before the ratio was written is none the ratio waits for.
func TestAFrontendReleasedBeforeTheRatioDoesNotDelayIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	in := e.input(e.group("web"))
	gone, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE ingress_frontends SET state = 'releasing', changed_at = clock_timestamp() WHERE id = $1`, gone)
	e.writeRatio(in.Target.UUID)
	in.Group = e.group("vpn")
	added, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE ingress_frontends SET state = 'applied', changed_at = clock_timestamp() + interval '1 hour' WHERE id = $1`, added)
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		return e.writer.RecordTrafficApplied(t.Context(), tx, in.Target.UUID)
	}); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM deployments d JOIN replica_groups g ON g.deployment_id = d.id
		WHERE d.id = $1 AND d.traffic_applied_at = g.traffic_weight_changed_at`, in.Target.UUID); n != 1 {
		t.Fatal("the applied time is not that of the write of the ratio")
	}
}

// writeRatio inserts the replica group of the deployment with a ratio written now.
func (e *env) writeRatio(deployment uuid.UUID) {
	e.t.Helper()
	if err := dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(e.t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(e.t.Context(), `INSERT INTO replica_groups (id, deployment_id, current_revision_id, session_group_id, state, state_changed_at, traffic_weight_changed_at)
			VALUES (gen_random_uuid(), $1, gen_random_uuid(), gen_random_uuid(), 'ready', now(), clock_timestamp())`, deployment)
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) text(sql string, args ...any) string {
	e.t.Helper()
	var s string
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}
