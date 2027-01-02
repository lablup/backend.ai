package migrate_test

import "testing"

// A negative uid or main gid of a revision is refused.
func TestMigration0161ChecksTheAccountOfARevision(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "revision_content_limits")
	db.SetMaxOpenConns(1)
	mustUpThrough(t, db, "revision_content_limits")
	// The revision names a deployment that is not a row of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	for _, column := range []string{"container_uid", "container_main_gid"} {
		_, err := db.ExecContext(t.Context(), `INSERT INTO public.deployment_revisions (id, deployment_id, revision_number, `+column+`)
			VALUES (public.uuid_generate_v7(), public.uuid_generate_v7(), 1, -1)`)
		wantError(t, err, "ck_deployment_revisions_"+column)
	}
}
