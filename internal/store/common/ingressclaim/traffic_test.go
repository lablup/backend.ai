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
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO replica_groups (id, deployment_id, current_revision_id, session_group_id, state, state_changed_at, traffic_weight_changed_at)
			VALUES (gen_random_uuid(), $1, gen_random_uuid(), gen_random_uuid(), 'ready', now(), clock_timestamp())`, in.Target.UUID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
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
}
