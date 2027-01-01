package migrate_test

import "testing"

const (
	rSlot    = `(SELECT id FROM public.resource_slot_types WHERE slot_name = 'cpu')`
	rReplica = "0192a1b2-0157-7000-8000-000000000001"
	rDevice  = "0192a1b2-0157-7000-8000-000000000002"
)

// The allocations and devices that exist stay those of their kernels.
func TestMigration0157KeepsTheAllocationsAndDevicesOfKernels(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "replica_allocations")
	db.SetMaxOpenConns(1)
	seedKernel(t, db)
	// The device names an agent device that is not a row of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.resource_allocations (kernel_id, resource_slot_type_id, requested) VALUES ($1, `+rSlot+`, 1)`, dKernel)
	mustExec(t, db, `INSERT INTO public.kernel_devices (kernel_id, agent_device_id, memory) VALUES ($1, $2, 1)`, dKernel, rDevice)
	mustExec(t, db, `SET session_replication_role = origin`)

	mustUpThrough(t, db, "replica_allocations")

	for _, table := range []string{"resource_allocations", "kernel_devices"} {
		wantText(t, db, "1", `SELECT count(*)::text FROM public.`+table+` WHERE kernel_id = '`+dKernel+`' AND replica_id IS NULL`)
	}
}

// An allocation and a device record belong to a kernel or to a replica, never both or neither.
func TestMigration0157ARecordBelongsToOneSubject(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "replica_allocations")
	db.SetMaxOpenConns(1)
	// The rows name kernels, replicas and devices that are not rows of the database.
	mustExec(t, db, `SET session_replication_role = replica`)
	for _, c := range []struct{ constraint, insert string }{
		{"ck_resource_allocations_subject", `INSERT INTO public.resource_allocations (kernel_id, replica_id, resource_slot_type_id, requested)
			VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, ` + rSlot + `, 1)`},
		{"ck_kernel_devices_subject", `INSERT INTO public.kernel_devices (kernel_id, replica_id, agent_device_id, memory)
			VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, '` + rDevice + `', 1)`},
	} {
		for _, subject := range [][2]string{{dKernel, rReplica}, {"", ""}} {
			_, err := db.ExecContext(t.Context(), c.insert, subject[0], subject[1])
			wantRefused(t, err, c.constraint)
		}
		mustExec(t, db, c.insert, dKernel, "")
		mustExec(t, db, c.insert, "", rReplica)
	}
	_, err := db.ExecContext(t.Context(), `INSERT INTO public.resource_allocations (replica_id, resource_slot_type_id, requested) VALUES ($1, `+rSlot+`, 1)`, rReplica)
	wantRefused(t, err, "uq_resource_allocations_replica_id")
	_, err = db.ExecContext(t.Context(), `INSERT INTO public.kernel_devices (replica_id, agent_device_id, memory) VALUES ($1, $2, 1)`, rReplica, rDevice)
	wantRefused(t, err, "uq_kernel_devices_replica_id_agent_device_id")
}
