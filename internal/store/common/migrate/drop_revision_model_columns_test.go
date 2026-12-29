package migrate_test

import (
	"database/sql"
	"testing"
)

const dropModelColumnsStep = "drop_revision_model_columns"

// dropColumnsRows are a revision whose model revision holds its model values and the preset
// value of the revision, and revisions that hold no model value.
const dropColumnsRows = `
SET session_replication_role = replica;
INSERT INTO public.deployment_revisions (id, deployment_id, revision_number, runtime_variant_id, model_vfolder_id, model_definition) VALUES
	('0192b000-0000-7000-8000-0000000000a1', '0192b000-0000-7000-8000-0000000000d1', 1, '0192b000-0000-7000-8000-0000000000c1',
		'0192b000-0000-7000-8000-0000000000c2', '{"models":[]}'),
	('0192b000-0000-7000-8000-0000000000a2', '0192b000-0000-7000-8000-0000000000d1', 2, NULL, NULL, 'null');
INSERT INTO public.model_revisions (model_deployment_id, revision_number, deployment_revision_id, runtime_variant_id, model_vfolder_id, model_definition_override) VALUES
	('0192b000-0000-7000-8000-0000000000d1', 1, '0192b000-0000-7000-8000-0000000000a1', '0192b000-0000-7000-8000-0000000000c1',
		'0192b000-0000-7000-8000-0000000000c2', '{"models":[]}');
INSERT INTO public.deployment_revision_runtime_variant_preset_values (deployment_revision_id, preset_target, value_type, key, value)
	VALUES ('0192b000-0000-7000-8000-0000000000a1', 'env', 'str', 'A', '1');
INSERT INTO public.model_revision_preset_values (model_revision_id, preset_target, value_type, key, value)
	SELECT id, 'env', 'str', 'A', '1' FROM public.model_revisions;
SET session_replication_role = origin;
`

func openBeforeDrop(t *testing.T) *sql.DB {
	t.Helper()
	db := openBefore(t, dropModelColumnsStep)
	mustExec(t, db, dropColumnsRows)
	return db
}

func TestDropModelColumnsStopsOnAValueNoModelRevisionHolds(t *testing.T) {
	t.Parallel()
	const moved, other = "0192b000-0000-7000-8000-0000000000a1", "0192b000-0000-7000-8000-0000000000a2"
	cases := map[string]struct{ mutation, id, fix string }{
		"a revision with no model revision": {
			// The runtime variant is not created.
			`SET session_replication_role = replica; UPDATE public.deployment_revisions SET runtime_variant_id = gen_random_uuid()
				WHERE id = '` + other + `'; SET session_replication_role = origin`, other,
			`UPDATE public.deployment_revisions SET runtime_variant_id = NULL WHERE id = '` + other + `'`,
		},
		"a definition the model revision has not": {
			`UPDATE public.model_revisions SET model_definition_override = NULL`, moved,
			`UPDATE public.model_revisions SET model_definition_override = '{"models":[]}'`,
		},
		"a preset value the model revision has not": {
			`UPDATE public.model_revision_preset_values SET value = '2'`, moved,
			`UPDATE public.model_revision_preset_values SET value = '1'`,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := openBeforeDrop(t)
			mustExec(t, db, c.mutation)
			wantError(t, upThrough(t, db, dropModelColumnsStep), "1 rows", c.id)
			mustExec(t, db, c.fix)
			mustUpThrough(t, db, dropModelColumnsStep)
		})
	}
}

func TestDropModelColumnsKeepsTheValuesInTheModelRevisions(t *testing.T) {
	t.Parallel()
	db := openBeforeDrop(t)
	mustUpThrough(t, db, dropModelColumnsStep)
	wantText(t, db, "true", `SELECT model_definition_resolved::text FROM public.model_revisions`)
	wantText(t, db, "0", `SELECT count(*)::text FROM information_schema.columns WHERE table_schema = 'public'
		AND table_name = 'deployment_revisions' AND (column_name LIKE 'model\_%' OR column_name IN ('runtime_variant_id', 'revision_preset_id'))`)
	wantText(t, db, "0", `SELECT count(*)::text FROM information_schema.tables WHERE table_name = 'deployment_revision_runtime_variant_preset_values'`)
}
