package migrate_test

import (
	"database/sql"
	"io/fs"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/migrations"
)

const ingressGatewayScopeStep = "ingress_gateway_scope"

// An existing ingress gateway leaves the global scope for its group, as a create makes it now, and
// a second run of the statements changes nothing.
func TestMigration0133IngressGatewayScopeMigrationMovesTheGraphToTheGroup(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressGatewayScopeStep)
	group := queryID(t, db, `SELECT id FROM public.ingress_gateway_groups WHERE name = 'default-public'`)
	env := queryID(t, db, `INSERT INTO public.execution_environments (name, kind) VALUES ('e1', 'fake') RETURNING id`)
	gateway := queryID(t, db, `INSERT INTO public.ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind)
		VALUES ($1, $2, 'fake') RETURNING id`, group, env)
	// The rows a create made before: the node, its self rows and those of the global scope.
	node := queryID(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('ingress_gateway', $1) RETURNING id`, gateway)
	global := queryID(t, db, `SELECT v.id FROM public.virtual_entities v JOIN public.global_entities g ON g.id = v.entity_id
		WHERE v.entity_type = 'global' AND g.name = 'global'`)
	for _, holder := range []string{node, global} {
		mustExec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, holder, node)
		mustExec(t, db, `INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id) VALUES ($1, $2)`, node, holder)
	}

	mustUpThrough(t, db, ingressGatewayScopeStep)

	want := []string{"govern ingress_gateway -", "govern ingress_gateway_group -", "own ingress_gateway false", "own ingress_gateway_group false"}
	if got := gatewayGraph(t, db, node); !slices.Equal(got, want) {
		t.Errorf("graph rows = %q, want %q", got, want)
	}
	names, err := fs.Glob(migrations.Files, "*_"+ingressGatewayScopeStep+".sql")
	if err != nil || len(names) != 1 {
		t.Fatalf("migration files = %q, %v", names, err)
	}
	file, err := fs.ReadFile(migrations.Files, names[0])
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, string(file))
	if got := gatewayGraph(t, db, node); !slices.Equal(got, want) {
		t.Errorf("graph rows after a second run = %q, want %q", got, want)
	}
}

// gatewayGraph is the own and govern rows of the node: the type of the holder, and whether an own
// row is capped or the cap of a govern row.
func gatewayGraph(t *testing.T, db *sql.DB, node string) []string {
	t.Helper()
	return sortedColumn(t, db, `SELECT 'own ' || s.entity_type || ' ' || m.capped FROM public.entity_memberships m
			JOIN public.virtual_entities s ON s.id = m.virtual_entity_id WHERE m.member_entity_id = $1
		UNION ALL SELECT 'govern ' || s.entity_type || ' ' || COALESCE(b.permission_cap::text, '-') FROM public.scope_bindings b
			JOIN public.virtual_entities s ON s.id = b.scope_entity_id WHERE b.virtual_entity_id = $1`, node)
}

// An installed database takes from the migration the bits of `ingress_gateway` that the seed files
// give a new database, on the presets and on the roles made from them.
func TestMigration0133IngressGatewayBitsOfTheMigrationAreThoseOfTheSeed(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressGatewayScopeStep)
	const domainID = "0192a1b2-1330-7000-8000-0000000000d1"
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', $1)`, domainID)
	var want []string
	for _, preset := range seedPresets(t) {
		scopeType := preset.ScopeType
		if scopeType == "public" {
			scopeType = "global"
		}
		id := queryID(t, db, `INSERT INTO public.role_presets (name, scope_type) VALUES ('`+preset.Name+`', '`+scopeType+`') RETURNING id`)
		// The migration reads the preset of a role, not the scope of the role.
		mustExec(t, db, `INSERT INTO public.roles (name, source, scope_type, scope_id, role_preset_id, updated_at)
			VALUES ($1, 'system', 'domain', $2, $3, now())`, preset.Name, domainID, id)
		if bits := permissionBits(t, preset.Permissions["ingress_gateway"]); bits != 0 {
			want = append(want, preset.Name+" "+itoa(bits))
		}
	}
	slices.Sort(want)
	if len(want) == 0 {
		t.Fatal("no seed preset reads ingress gateways")
	}

	mustUpThrough(t, db, ingressGatewayScopeStep)

	for _, q := range []string{
		`SELECT p.name || ' ' || sum(x.permission) FROM public.role_presets p
			JOIN public.role_permission_presets x ON x.role_preset_id = p.id AND x.entity_type = 'ingress_gateway' GROUP BY p.name`,
		`SELECT r.name || ' ' || sum(x.permission) FROM public.roles r
			JOIN public.permissions x ON x.role_id = r.id AND x.entity_type = 'ingress_gateway' GROUP BY r.name`,
	} {
		if got := sortedColumn(t, db, q); !slices.Equal(got, want) {
			t.Errorf("bits = %q, want %q", got, want)
		}
	}
}
