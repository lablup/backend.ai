package migrate_test

import (
	"database/sql"
	"testing"
)

const (
	wWaiting    = "0192a1b2-0161-7000-8000-000000000001"
	wDependency = "0192a1b2-0161-7000-8000-000000000002"
)

// openWaiting returns a database through the migration with two sessions, on one connection.
func openWaiting(t *testing.T) *sql.DB {
	t.Helper()
	db := openThrough(t, "session_wait_reasons")
	db.SetMaxOpenConns(1)
	// The sessions name rows that are not in the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	for _, id := range []string{wWaiting, wDependency} {
		mustExec(t, db, `INSERT INTO public.sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ($1, 's', 'interactive', 0, 1, public.uuid_generate_v7(), public.uuid_generate_v7(), public.uuid_generate_v7(), 'pending', 'strict', '{}', 'running', now(), now())`, id)
	}
	mustExec(t, db, `SET session_replication_role = origin`)
	return db
}

func TestMigration0161ChecksTheKindAndTheScopeOfAWaitReason(t *testing.T) {
	t.Parallel()
	db := openWaiting(t)
	const insert = `INSERT INTO public.session_wait_reasons (session_id, kind, message, limit_scope) VALUES ($1, $2, 'm', $3)`
	_, err := db.ExecContext(t.Context(), insert, wWaiting, "other", "user")
	wantViolation(t, err, "ck_session_wait_reasons_kind")
	_, err = db.ExecContext(t.Context(), insert, wWaiting, "session_limit", "other")
	wantViolation(t, err, "ck_session_wait_reasons_limit_scope")
	mustExec(t, db, insert, wWaiting, "session_limit", "user")
}

func TestMigration0161AWaitReasonFollowsItsSessions(t *testing.T) {
	t.Parallel()
	db := openWaiting(t)
	mustExec(t, db, `INSERT INTO public.session_wait_reasons (session_id, kind, message, depends_on) VALUES ($1, 'dependency', 'm', $2)`, wWaiting, wDependency)

	mustExec(t, db, `DELETE FROM public.sessions WHERE id = $1`, wDependency)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.session_wait_reasons WHERE depends_on IS NULL`)

	mustExec(t, db, `DELETE FROM public.sessions WHERE id = $1`, wWaiting)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.session_wait_reasons`)
}
