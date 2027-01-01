package migrate_test

import (
	"database/sql"
	"testing"
)

const defaultPoliciesStep = "default_policies"

// policyGraphRows counts the rows of the node of a policy: the node, the own and govern edges to
// itself and the own and govern edges of the global node.
type policyKind struct{ entityType, table string }

type graphRows struct{ nodes, owns, governs int }

func policyGraphRows(t *testing.T, db *sql.DB, k policyKind) graphRows {
	t.Helper()
	var g graphRows
	err := db.QueryRowContext(t.Context(), `SELECT
		(SELECT count(*) FROM public.virtual_entities ve JOIN public.`+k.table+` p ON p.id = ve.entity_id WHERE ve.entity_type = $1 AND p.name = $2),
		(SELECT count(*) FROM public.entity_memberships em
			JOIN public.virtual_entities ve ON ve.id = em.member_entity_id AND ve.entity_type = $1
			JOIN public.`+k.table+` p ON p.id = ve.entity_id AND p.name = $2
			WHERE NOT em.capped AND (em.virtual_entity_id = ve.id OR em.virtual_entity_id IN (
				SELECT g.id FROM public.virtual_entities g JOIN public.global_entities ge ON ge.id = g.entity_id AND ge.name = 'global' WHERE g.entity_type = 'global'))),
		(SELECT count(*) FROM public.scope_bindings sb
			JOIN public.virtual_entities ve ON ve.id = sb.virtual_entity_id AND ve.entity_type = $1
			JOIN public.`+k.table+` p ON p.id = ve.entity_id AND p.name = $2
			WHERE sb.permission_cap IS NULL AND (sb.scope_entity_id = ve.id OR sb.scope_entity_id IN (
				SELECT g.id FROM public.virtual_entities g JOIN public.global_entities ge ON ge.id = g.entity_id AND ge.name = 'global' WHERE g.entity_type = 'global')))`,
		k.entityType, "default").Scan(&g.nodes, &g.owns, &g.governs)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestMigration0072DefaultPoliciesAreMadeOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	db := openThrough(t, defaultPoliciesStep)
	wantText(t, db, "default|true|true|UNLIMITED", `SELECT name || '|' || is_user_default || '|' || is_project_default || '|' || default_for_unspecified FROM public.resource_policies`)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.resource_policy_slots`)
	wantText(t, db, "default|true|true|8", `SELECT name || '|' || is_user_default || '|' || is_project_default || '|' || cardinality(permissions) FROM public.storage_policies`)
	wantText(t, db, "|", `SELECT coalesce(max_vfolder_count::text, '') || '|' || coalesce(max_quota_scope_size::text, '') FROM public.storage_policies`)
	for _, c := range []struct{ typ, table string }{{"resource_policy", "resource_policies"}, {"storage_policy", "storage_policies"}} {
		if g := policyGraphRows(t, db, policyKind{c.typ, c.table}); g != (graphRows{1, 2, 2}) {
			t.Errorf("%s graph rows = %+v, want 1, 2, 2", c.typ, g)
		}
	}
}

func TestMigration0072DefaultPoliciesLeaveAnExistingDefaultAlone(t *testing.T) {
	t.Parallel()
	db := openBefore(t, defaultPoliciesStep)
	mustExec(t, db, `INSERT INTO public.resource_policies (name, default_for_unspecified, is_user_default, is_project_default) VALUES ('mine', 'LIMITED', true, true)`)
	mustExec(t, db, `INSERT INTO public.storage_policies (name, is_user_default, is_project_default) VALUES ('mine', true, true)`)
	mustUpThrough(t, db, defaultPoliciesStep)
	wantText(t, db, "mine", `SELECT string_agg(name, ',') FROM public.resource_policies`)
	wantText(t, db, "mine", `SELECT string_agg(name, ',') FROM public.storage_policies`)
}

func TestMigration0072DefaultPoliciesFillOnlyTheMarkThatIsMissing(t *testing.T) {
	t.Parallel()
	db := openBefore(t, defaultPoliciesStep)
	mustExec(t, db, `INSERT INTO public.resource_policies (name, default_for_unspecified, is_user_default) VALUES ('mine', 'LIMITED', true)`)
	mustExec(t, db, `INSERT INTO public.storage_policies (name, is_project_default) VALUES ('mine', true)`)
	mustUpThrough(t, db, defaultPoliciesStep)
	wantText(t, db, "default|false|true,mine|true|false", `SELECT string_agg(name || '|' || is_user_default || '|' || is_project_default, ',' ORDER BY name) FROM public.resource_policies`)
	wantText(t, db, "default|true|false,mine|false|true", `SELECT string_agg(name || '|' || is_user_default || '|' || is_project_default, ',' ORDER BY name) FROM public.storage_policies`)
}

func TestMigration0072DefaultPoliciesMarkAnExistingPolicyNamedDefault(t *testing.T) {
	t.Parallel()
	db := openBefore(t, defaultPoliciesStep)
	mustExec(t, db, `INSERT INTO public.resource_policies (name, default_for_unspecified) VALUES ('default', 'LIMITED')`)
	mustUpThrough(t, db, defaultPoliciesStep)
	wantText(t, db, "default|true|true|LIMITED", `SELECT name || '|' || is_user_default || '|' || is_project_default || '|' || default_for_unspecified FROM public.resource_policies`)
	if g := policyGraphRows(t, db, policyKind{"resource_policy", "resource_policies"}); g.nodes != 1 {
		t.Errorf("nodes = %d, want 1", g.nodes)
	}
}
