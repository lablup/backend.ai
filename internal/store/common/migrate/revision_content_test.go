package migrate_test

import "testing"

// The revisions that exist are incomplete and set none of the values of a complete one.
func TestMigration0160LeavesTheRevisionsThatExistIncomplete(t *testing.T) {
	t.Parallel()
	const revision = "0192a1b2-0160-7000-8000-000000000001"
	db := openBefore(t, "revision_content")
	db.SetMaxOpenConns(1)
	// The revision names a deployment that is not a row of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.deployment_revisions (id, deployment_id, revision_number) VALUES ($1, public.uuid_generate_v7(), 1)`, revision)
	mustExec(t, db, `SET session_replication_role = origin`)

	mustUpThrough(t, db, "revision_content")

	wantText(t, db, "1", `SELECT count(*)::text FROM public.deployment_revisions WHERE id = '`+revision+`'
		AND NOT content_complete AND container_uid IS NULL AND container_main_gid IS NULL AND supplementary_gids = '{}'
		AND NOT use_sudo AND interpolation_delimiters IS NULL AND image_command IS NULL AND image_service_ports = ''`)
}
