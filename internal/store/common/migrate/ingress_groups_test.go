package migrate_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const ingressGatewayGroupsStep = "ingress_groups"

// The domains and projects that exist, a soft-deleted and a node-less one included, may use both
// default groups, and the scope governs each group under READ.
func TestMigration0113IngressGatewayGroupsMigrationAllowsTheExistingDomainsAndProjects(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressGatewayGroupsStep)
	domain := queryID(t, db, `INSERT INTO public.domains (name, state) VALUES ('d1', 'ready') RETURNING id`)
	queryID(t, db, `INSERT INTO public.domains (name, state, deleted_at) VALUES ('d2', 'deleted', now()) RETURNING id`)
	mustExec(t, db, `INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
	mustExec(t, db, `INSERT INTO public.projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ('p1', '{}', '{}', 'pp', 'general', $1)`, domain)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', $1)`, domain)

	mustUpThrough(t, db, ingressGatewayGroupsStep)

	wantText(t, db, "default-authenticated:authenticated:external:true,default-public:public:external:true",
		`SELECT string_agg(name || ':' || purpose || ':' || network || ':' || is_default, ',' ORDER BY name) FROM public.ingress_groups
		WHERE wildcard_domain IS NULL`)
	if n := count(t, db, `SELECT count(*) FROM public.ingress_groups g
		CROSS JOIN (SELECT 'domain' AS t, id FROM public.domains UNION ALL SELECT 'project', id FROM public.projects) e
		LEFT JOIN public.entity_ingress_group_relations r ON r.ingress_group_id = g.id AND r.entity_type = e.t AND r.entity_id = e.id
		LEFT JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_group' AND gn.entity_id = g.id
		LEFT JOIN public.virtual_entities sn ON sn.entity_type = e.t AND sn.entity_id = e.id
		LEFT JOIN public.scope_bindings b ON b.virtual_entity_id = gn.id AND b.scope_entity_id = sn.id AND b.permission_cap = 1
		WHERE r.entity_id IS NULL OR b.virtual_entity_id IS NULL`); n != 0 {
		t.Errorf("domains and projects without the relation or the govern edge of a default group = %d", n)
	}
	wantText(t, db, "6", `SELECT count(*)::text FROM public.entity_ingress_group_relations`)
	// The API gives the group READ on the scope too when it makes the relation.
	wantText(t, db, "6", `SELECT count(*)::text FROM public.entity_ingress_group_relations r
		JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_group' AND gn.entity_id = r.ingress_group_id
		JOIN public.virtual_entities sn ON sn.entity_type = r.entity_type AND sn.entity_id = r.entity_id
		JOIN public.entity_memberships m ON m.virtual_entity_id = gn.id AND m.member_entity_id = sn.id AND m.capped
		JOIN public.entity_membership_caps c ON c.membership_id = m.id AND c.permission = 1 AND c.all_fields`)
	// p1 had no node, and d1 a node with no rows.
	for scope, sel := range map[string]string{
		"project": `SELECT id FROM public.projects WHERE name = 'p1'`,
		"domain":  `SELECT id FROM public.domains WHERE name = 'd1'`,
	} {
		if own, govern := selfEdges(t, db, scope, sel); own != "1" || govern != "1" {
			t.Errorf("%s: self own %s, self govern %s, want 1 and 1", scope, own, govern)
		}
		if own, govern := scopesOf(t, db, scope, sel); own != "global" || govern != "global" {
			t.Errorf("%s: owned by %q, governed by %q, want global", scope, own, govern)
		}
	}
	wantText(t, db, "1:1", `SELECT count(DISTINCT em.member_entity_id)::text || ':' || count(DISTINCT sb.virtual_entity_id)::text
		FROM public.projects p
		JOIN public.virtual_entities pv ON pv.entity_type = 'project' AND pv.entity_id = p.id
		JOIN public.virtual_entities dv ON dv.entity_type = 'domain' AND dv.entity_id = p.domain_id
		LEFT JOIN public.entity_memberships em ON em.virtual_entity_id = dv.id AND em.member_entity_id = pv.id
		LEFT JOIN public.scope_bindings sb ON sb.virtual_entity_id = pv.id AND sb.scope_entity_id = dv.id AND sb.permission_cap IS NULL
		WHERE p.name = 'p1'`)
	for _, name := range []string{"default-public", "default-authenticated"} {
		sel := `SELECT id FROM public.ingress_groups WHERE name = '` + name + `'`
		if own, govern := selfEdges(t, db, "ingress_group", sel); own != "1" || govern != "1" {
			t.Errorf("%s: self own %s, self govern %s, want 1 and 1", name, own, govern)
		}
		if own, govern := scopesOf(t, db, "ingress_group", sel); own != "global" || govern != "global" {
			t.Errorf("%s: owned by %q, governed by %q", name, own, govern)
		}
	}
}

// An installed database takes from the migration the bits of `ingress_gateway_group` that the seed files
// give a new database, on the presets and on the roles made from them.
func TestMigration0113IngressGatewayGroupBitsOfTheMigrationAreThoseOfTheSeed(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressGatewayGroupsStep)
	const domainID = "0192a1b2-1120-7000-8000-0000000000d1"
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
		if bits := permissionBits(t, preset.Permissions["ingress_gateway_group"]); bits != 0 {
			want = append(want, preset.Name+" "+itoa(bits))
		}
	}
	slices.Sort(want)

	mustUpThrough(t, db, ingressGatewayGroupsStep)

	for _, q := range []string{
		`SELECT p.name || ' ' || sum(x.permission) FROM public.role_presets p
			JOIN public.role_permission_presets x ON x.role_preset_id = p.id AND x.entity_type = 'ingress_group' GROUP BY p.name`,
		`SELECT r.name || ' ' || sum(x.permission) FROM public.roles r
			JOIN public.permissions x ON x.role_id = r.id AND x.entity_type = 'ingress_group' GROUP BY r.name`,
	} {
		if got := sortedColumn(t, db, q); !slices.Equal(got, want) {
			t.Errorf("bits = %q, want %q", got, want)
		}
	}
}

// wantViolation wants err to be the refusal of a statement by the constraint.
func wantViolation(t *testing.T, err error, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != constraint {
		t.Errorf("got %v, want a refusal by %s", err, constraint)
	}
}

func insertID(t *testing.T, pool *pgxpool.Pool, query string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func defaultGroup(t *testing.T, pool *pgxpool.Pool, purpose string) uuid.UUID {
	t.Helper()
	return insertID(t, pool, `SELECT id FROM public.ingress_gateway_groups WHERE purpose = $1 AND is_default`, purpose)
}

// ingressGatewayRow is the values of an insert into ingress gateways; a nil Gateway column is NULL.
type ingressGatewayRow struct {
	group, env      uuid.UUID
	kind            string
	namespace, name any
}

func insertIngressGateway(t *testing.T, pool *pgxpool.Pool, r ingressGatewayRow) error {
	t.Helper()
	_, err := pool.Exec(t.Context(), `INSERT INTO public.ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ($1, $2, $3, $4, $5)`, r.group, r.env, r.kind, r.namespace, r.name)
	return err
}

func TestIngressGatewayConstraints(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	public, authenticated := defaultGroup(t, pool, "public"), defaultGroup(t, pool, "authenticated")
	env := insertID(t, pool, `INSERT INTO public.execution_environments (name, kind) VALUES ('e1', 'fake') RETURNING id`)
	other := insertID(t, pool, `INSERT INTO public.execution_environments (name, kind) VALUES ('e2', 'fake') RETURNING id`)
	first := ingressGatewayRow{group: public, env: env, kind: "kubernetes", namespace: "ns", name: "gw"}
	if err := insertIngressGateway(t, pool, first); err != nil {
		t.Fatal(err)
	}

	refused := []struct {
		constraint string
		row        ingressGatewayRow
	}{
		{"uq_ingress_gateways_group_id_execution_environment_id", ingressGatewayRow{public, env, "kubernetes", "ns", "another"}},
		{"uq_ingress_gateways_gateway", ingressGatewayRow{authenticated, env, "kubernetes", "ns", "gw"}},
		{"ck_ingress_gateways_kubernetes_gateway", ingressGatewayRow{authenticated, env, "kubernetes", nil, "gw2"}},
		{"ck_ingress_gateways_kubernetes_gateway", ingressGatewayRow{authenticated, env, "kubernetes", "ns", nil}},
		{"ck_ingress_gateways_gateway_namespace", ingressGatewayRow{authenticated, env, "kubernetes", "", "gw2"}},
		{"ck_ingress_gateways_gateway_name", ingressGatewayRow{authenticated, env, "kubernetes", "ns", ""}},
	}
	for _, c := range refused {
		wantViolation(t, insertIngressGateway(t, pool, c.row), c.constraint)
	}
	accepted := []ingressGatewayRow{
		{authenticated, env, "kubernetes", "ns2", "gw"},
		{authenticated, other, "kubernetes", "ns", "gw"},
		// A kind with no Gateway leaves the columns NULL, which are not compared.
		{public, other, "another", nil, nil},
	}
	for _, r := range accepted {
		if err := insertIngressGateway(t, pool, r); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
}

func TestIngressGatewayGroupConstraints(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	const insert = `INSERT INTO public.ingress_gateway_groups (name, purpose, network, wildcard_domain, https_ports, tcp_ports, is_default)
		VALUES ($1, 'public', 'external', $2, $3, $4, $5)`
	if _, err := pool.Exec(t.Context(), insert, "a", "apps.example.com", []int32{443, 8443}, []int32{22}, false); err != nil {
		t.Fatal(err)
	}
	none := []int32{}
	refused := func(constraint string, args ...any) {
		t.Helper()
		_, err := pool.Exec(t.Context(), insert, args...)
		wantViolation(t, err, constraint)
	}
	refused("uq_ingress_gateway_groups_name", "a", nil, none, none, false)
	refused("uq_ingress_gateway_groups_wildcard_domain", "b", "apps.example.com", none, none, false)
	refused("uq_ingress_gateway_groups_default_purpose", "b", nil, none, none, true)
	refused("ck_ingress_gateway_groups_wildcard_domain", "b", "Apps.example.com", none, none, false)
	refused("ck_ingress_gateway_groups_https_ports", "b", nil, []int32{0}, none, false)
	refused("ck_ingress_gateway_groups_tcp_ports", "b", nil, none, []int32{443}, false)
	refused("ck_ingress_gateway_groups_ports_disjoint", "b", nil, []int32{80}, []int32{80}, false)
}

// Only a domain and a project that exist may use a group, and the relations of one go with its node.
func TestIngressGatewayGroupRelations(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	group := defaultGroup(t, pool, "public")
	const insert = `INSERT INTO public.entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id) VALUES ($1, $2, $3)`
	node := func(entityType string) entity.RuntimeID {
		id := uuid.Must(uuid.NewV7())
		if _, err := pool.Exec(t.Context(), `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, entityType, id); err != nil {
			t.Fatal(err)
		}
		return entity.RuntimeID{Type: entity.Type(entityType), UUID: id}
	}
	session := node("session")
	_, err := pool.Exec(t.Context(), insert, group, "session", session.UUID)
	wantViolation(t, err, "ck_entity_ingress_gateway_group_relations_entity_type")
	_, err = pool.Exec(t.Context(), insert, group, "project", uuid.Must(uuid.NewV7()))
	wantViolation(t, err, "fk_entity_ingress_gateway_group_relations_virtual_entities")

	scopes := []entity.RuntimeID{node("domain"), node("project")}
	for _, s := range scopes {
		if _, err := pool.Exec(t.Context(), insert, group, string(s.Type), s.UUID); err != nil {
			t.Fatal(err)
		}
	}
	// The purge of a domain or a project takes its node down.
	err = dbtest.InTx(t, pool, func(tx pgx.Tx) error { return graph.New().TeardownAll(t.Context(), tx, scopes) })
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM public.entity_ingress_gateway_group_relations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("relations left after the purge = %d", n)
	}
}
