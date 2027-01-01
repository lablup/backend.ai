package migrate_test

import "testing"

const replicaGroupSessionGroupStep = "replica_group_session_group"

func TestMigration0159ReplicaGroupsMayHaveNoSessionGroup(t *testing.T) {
	t.Parallel()
	db := openBefore(t, replicaGroupSessionGroupStep)
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// The rows of the other tables are left out: the foreign keys are off on this connection.
	if _, err := conn.ExecContext(t.Context(), `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO public.replica_groups (deployment_id, session_group_id, state, state_changed_at)
		VALUES (public.uuid_generate_v7(), $1, 'ready', now())`
	sessionGroup := queryID(t, db, `SELECT public.uuid_generate_v7()`)
	if _, err := conn.ExecContext(t.Context(), insert, sessionGroup); err != nil {
		t.Fatal(err)
	}

	mustUpThrough(t, db, replicaGroupSessionGroupStep)

	if got := queryText(t, db, `SELECT session_group_id::text FROM public.replica_groups`); got != sessionGroup {
		t.Errorf("session group of the existing group = %s, want %s", got, sessionGroup)
	}
	for range 2 {
		if _, err := conn.ExecContext(t.Context(), insert, nil); err != nil {
			t.Fatalf("a group without a session group: %v", err)
		}
	}
	_, err = conn.ExecContext(t.Context(), insert, sessionGroup)
	wantViolation(t, err, "uq_replica_groups_session_group_id")
}
