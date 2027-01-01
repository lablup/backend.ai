package migrate_test

import "testing"

// The GPU columns of the node resources and the function that reads them are gone, and the
// capacity of a row that had them stays.
func TestMigration0103NodeGPUColumnsAreDroppedFromRowsThatHaveThem(t *testing.T) {
	t.Parallel()
	const step = "drop_node_gpu_columns"
	db := openBefore(t, step)
	exec(t, db, `SET session_replication_role = replica`)
	exec(t, db, `INSERT INTO public.agent_resources (agent_id, resource_slot_type_id, capacity, device_count, device_memory, device_shareable)
		SELECT gen_random_uuid(), id, 80, 2, 40, 1 FROM public.resource_slot_types WHERE slot_name = 'cuda.mem'`)
	mustUpThrough(t, db, step)

	wantText(t, db, "0", `SELECT count(*)::text FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'agent_resources' AND column_name LIKE 'device\_%'`)
	wantText(t, db, "0", `SELECT count(*)::text FROM pg_proc WHERE proname = 'agent_free_cuda_devices'`)
	wantText(t, db, "80.000000", `SELECT capacity::text FROM public.agent_resources`)
}
