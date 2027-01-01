package migrate_test

import "testing"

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
