package migrate_test

import (
	"strings"
	"testing"
)

// A name is taken once by a user, holds at most 64 characters and is not empty.
func TestMigration0156AChatConnectionNameIsUniqueOfItsUser(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "chat_connections")
	db.SetMaxOpenConns(1)
	// The rows name users that are not rows of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	const user = "0192a1b2-0156-7000-8000-000000000001"
	const insert = `INSERT INTO public.chat_connections (user_id, name, base_url) VALUES ($1, $2, 'https://h.example.com')`
	mustExec(t, db, insert, user, "a")
	mustExec(t, db, insert, "0192a1b2-0156-7000-8000-000000000002", "a")
	for _, name := range []string{"a", ""} {
		if _, err := db.ExecContext(t.Context(), insert, user, name); err == nil {
			t.Errorf("a second row of the name %q is stored", name)
		}
	}
}

// A name holds 64 characters and no more, and the connections of a user go with the user.
func TestMigration0156AChatConnectionHasALimitedNameAndGoesWithItsUser(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "chat_connections")
	db.SetMaxOpenConns(1)
	const user = "0192a1b2-0156-7000-8000-000000000003"
	// The user names a domain and policies that are not rows of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.users (id, username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		VALUES ($1, 'chat', 'chat@example.com', public.uuid_generate_v7(), 'user', 'p', false, public.uuid_generate_v7(), public.uuid_generate_v7())`, user)
	mustExec(t, db, `SET session_replication_role = origin`)
	const insert = `INSERT INTO public.chat_connections (user_id, name, base_url) VALUES ($1, $2, 'https://h.example.com')`
	mustExec(t, db, insert, user, strings.Repeat("a", 64))
	if _, err := db.ExecContext(t.Context(), insert, user, strings.Repeat("a", 65)); err == nil {
		t.Error("a name of 65 characters is stored")
	}

	mustExec(t, db, `DELETE FROM public.users WHERE id = $1`, user)
	if got := queryText(t, db, `SELECT count(*)::text FROM public.chat_connections`); got != "0" {
		t.Errorf("%s connections remain after their user", got)
	}
}
