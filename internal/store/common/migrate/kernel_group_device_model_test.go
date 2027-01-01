package migrate_test

import "testing"

// The column is added to the existing kernel groups as NULL, and a requested device model stays.
func TestMigration0100KernelGroupDeviceModelKeepsTheExistingRows(t *testing.T) {
	t.Parallel()
	const step = "kernel_group_device_model"
	db := openBefore(t, step)
	seedKernel(t, db)
	const row = `SELECT concat_ws(':', id, session_id, role, replica_count, cuda_devices, created_at) FROM public.kernel_groups`
	before := queryText(t, db, row)

	mustUpThrough(t, db, step)

	wantText(t, db, before, row)
	wantText(t, db, "true", `SELECT (device_model_id IS NULL)::text FROM public.kernel_groups`)

	exec(t, db, `INSERT INTO public.device_models (id, display_name, memory) VALUES ($1, 'H100', 80)`, dModel)
	exec(t, db, `UPDATE public.kernel_groups SET device_model_id = $1`, dModel)
	if _, err := db.ExecContext(t.Context(), `DELETE FROM public.device_models WHERE id = $1`, dModel); err == nil {
		t.Error("a requested device model was deleted")
	}
}
