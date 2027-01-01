package migrate_test

import "testing"

func TestMigration0153TrialSelectionApplies(t *testing.T) {
	t.Parallel()
	openThrough(t, "trial_selection")
}
