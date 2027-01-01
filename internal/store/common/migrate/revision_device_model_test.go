package migrate_test

import "testing"

// The columns are added to both revision tables, and a device model is not deleted under them.
func TestMigration0102RevisionDeviceModelIsAddedToTheRevisionTables(t *testing.T) {
	t.Parallel()
	const step = "revision_device_model"
	db := openBefore(t, step)
	mustUpThrough(t, db, step)

	wantText(t, db, "deployment_revisions:uuid:YES,model_revisions:uuid:YES", `SELECT string_agg(concat_ws(':', table_name, data_type, is_nullable), ',' ORDER BY table_name)
		FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name = 'device_model_id' AND table_name IN ('deployment_revisions', 'model_revisions')`)
	wantText(t, db, "r,r", `SELECT string_agg(confdeltype::text, ',') FROM pg_constraint
		WHERE conname IN ('fk_deployment_revisions_device_model_id_device_models', 'fk_model_revisions_device_model_id_device_models')`)
}
