package migrate_test

import (
	"database/sql"
	"strings"
	"testing"
)

// The fixture rows are in the shape of main, which is the schema before the first migration of the
// session area (the file `firstSessionMigration`). The template of `storageDB` applies the
// migrations from there up to the first storage one; a test adds its rows and applies the storage
// migrations through the one it checks.
const firstSessionMigration = "0015"

// The ids of the fixture rows.
const (
	stDomain   = "0192a1b2-0100-7000-8000-000000000001"
	stUser1    = "0192a1b2-0100-7000-8000-000000000011"
	stUser2    = "0192a1b2-0100-7000-8000-000000000012"
	stPersonal = "0192a1b2-0100-7000-8000-000000000021"
	stOther    = "0192a1b2-0100-7000-8000-000000000022"
	stTeam     = "0192a1b2-0100-7000-8000-000000000023"
)

const storageFixture = `
INSERT INTO public.domains (id, name, state) VALUES ('` + stDomain + `', 'd1', 'ready');
INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
	VALUES ('up', 0, 0, 0, 0);
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0);
INSERT INTO public.keypair_resource_policies (name, is_default, default_for_unspecified, total_resource_slots, max_concurrent_sessions, max_containers_per_session, idle_timeout, allowed_vfolder_hosts)
	VALUES ('kp-default', true, 'LIMITED', '{}', 1, 1, 1, '{}');
INSERT INTO public.users (id, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled) VALUES
	('` + stUser1 + `', 'u1', 'u1@example.com', 'active', 'd1', '` + stDomain + `', 'user', 'up', false),
	('` + stUser2 + `', 'u2', 'u2@example.com', 'active', 'd1', '` + stDomain + `', 'user', 'up', false);
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles, creator_id) VALUES
	('` + stPersonal + `', 'u1', 'd1', 'personal', 'pp', '{}', '{}', ''::bytea, '` + stUser1 + `'),
	('` + stOther + `', 'u2', 'd1', 'personal', 'pp', '{}', '{}', ''::bytea, '` + stUser2 + `'),
	('` + stTeam + `', 'team', 'd1', 'general', 'pp', '{}', '{}', ''::bytea, NULL);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES
	('user', '` + stUser1 + `'), ('user', '` + stUser2 + `'),
	('project', '` + stPersonal + `'), ('project', '` + stOther + `'), ('project', '` + stTeam + `');
`

// storageDB is a database with the fixture rows of main, copied from a template that applied the
// migrations before the first storage one after the fixture.
func storageDB(t *testing.T) *sql.DB {
	t.Helper()
	return openSeeded(t, "unfinished_sessions", storageFixture, "storage_volumes")
}

// exec runs statements and fails the test on an error.
func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
}

// upOK applies the migrations through the file named NNNN_<through>.sql.
func upOK(t *testing.T, db *sql.DB, through string) {
	t.Helper()
	mustUpThrough(t, db, through)
}

// upFails applies the migrations through the file named NNNN_<through>.sql and wants an error
// that holds every text.
func upFails(t *testing.T, db *sql.DB, through string, want ...string) {
	t.Helper()
	err := upThrough(t, db, through)
	if err == nil {
		t.Fatalf("the migration passed, want an error with %q", want)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error = %v, want it to hold %q", err, w)
		}
	}
}

// text reads one column of one row.
func text(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var v sql.NullString
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&v); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	if !v.Valid {
		return "<null>"
	}
	return v.String
}

// column reads the first column of every row.
func column(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v.Valid {
			out = append(out, v.String)
		} else {
			out = append(out, "<null>")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// refuses runs a statement that a constraint of the new schema must refuse and wants the constraint in the error.
func refuses(t *testing.T, db *sql.DB, constraint string, statement ...any) {
	t.Helper()
	query, _ := statement[0].(string)
	_, err := db.ExecContext(t.Context(), query, statement[1:]...)
	if err == nil || !strings.Contains(err.Error(), constraint) {
		t.Errorf("err = %v, want a violation of %s\n%s", err, constraint, query)
	}
}
