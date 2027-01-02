package migrate_test

import "testing"

// An environment registered before has no capabilities recorded.
func TestMigration0164AddsTheCapabilitiesOfAnEnvironment(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "environment_capabilities")
	db.SetMaxOpenConns(1)
	mustExec(t, db, `INSERT INTO public.execution_environments (name, kind) VALUES ('env', 'fake')`)
	mustUpThrough(t, db, "environment_capabilities")
	var recorded bool
	if err := db.QueryRowContext(t.Context(), `SELECT capabilities IS NOT NULL FROM public.execution_environments`).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded {
		t.Error("capabilities are recorded for an environment registered before")
	}
}
