package migrate_test

import "testing"

const (
	uRecord  = "0192a1b2-0158-7000-8000-000000000001"
	uReplica = "0192a1b2-0158-7000-8000-000000000002"
)

// The usage records that exist stay those of their kernels.
func TestMigration0158KeepsTheUsageRecordsOfKernels(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "replica_usage_records")
	db.SetMaxOpenConns(1)
	// The record names a kernel, a session, a user and a project that are not rows of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.kernel_usage_records (id, kernel_id, session_id, user_id, project_id, domain_id, resource_group_id, period_start, period_end)
		VALUES ($1, $2, public.uuid_generate_v7(), public.uuid_generate_v7(), public.uuid_generate_v7(), public.uuid_generate_v7(), public.uuid_generate_v7(), now(), now())`, uRecord, dKernel)
	mustExec(t, db, `SET session_replication_role = origin`)

	mustUpThrough(t, db, "replica_usage_records")

	wantText(t, db, "1", `SELECT count(*)::text FROM public.kernel_usage_records
		WHERE id = '`+uRecord+`' AND kernel_id = '`+dKernel+`' AND session_id IS NOT NULL AND replica_id IS NULL`)
}

// A usage record has the kernel and the session of a kernel, or a replica alone.
func TestMigration0158AUsageRecordBelongsToOneSubject(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "replica_usage_records")
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	const insert = `INSERT INTO public.kernel_usage_records (kernel_id, session_id, replica_id, user_id, project_id, domain_id, resource_group_id, period_start, period_end)
		VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid,
			public.uuid_generate_v7(), public.uuid_generate_v7(), public.uuid_generate_v7(), public.uuid_generate_v7(), now(), now())`
	const session = "0192a1b2-0158-7000-8000-000000000003"
	for _, s := range [][3]string{
		{"", "", ""},
		{dKernel, "", ""},
		{"", session, ""},
		{dKernel, session, uReplica},
		{"", session, uReplica},
		{dKernel, "", uReplica},
	} {
		_, err := db.ExecContext(t.Context(), insert, s[0], s[1], s[2])
		wantRefused(t, err, "ck_kernel_usage_records_subject")
	}
	mustExec(t, db, insert, dKernel, session, "")
	mustExec(t, db, insert, "", "", uReplica)
}
