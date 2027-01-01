package migrate_test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/presettest"
	"github.com/lablup/backend.ai/migrations"
)

const ingressPermissionsStep = "ingress_permissions"

// applyAgain runs the statements of the file of a step once more.
func applyAgain(t *testing.T, db *sql.DB, step string) {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*_"+step+".sql")
	if err != nil || len(names) != 1 {
		t.Fatalf("files of %s: %v, %v", step, names, err)
	}
	body, err := fs.ReadFile(migrations.Files, names[0])
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, string(body))
}

// ingressBits is the bits of `ingress` of each role preset and role, a line each.
const ingressBits = `SELECT string_agg(line, E'\n' ORDER BY line COLLATE "C") FROM (
	SELECT 'preset ' || rp.name || ' ' || sum(x.permission) AS line
	FROM public.role_permission_presets x JOIN public.role_presets rp ON rp.id = x.role_preset_id
	WHERE x.entity_type = 'ingress' GROUP BY rp.id
	UNION ALL
	SELECT 'role ' || r.name || ' ' || sum(x.permission)
	FROM public.permissions x JOIN public.roles r ON r.id = x.role_id
	WHERE x.entity_type = 'ingress' GROUP BY r.id
) AS s`

func presetID(n int) string { return fmt.Sprintf("0192a1b2-1390-7000-8000-%012d", n) }

// A database upgraded from the default presets gets the `ingress` bits the seed files give a new
// one.
func TestMigration0139UpgradedDefaultRolesGetTheIngressPermissionsOfTheSeeds(t *testing.T) {
	t.Parallel()
	presets, err := presettest.RolePresets("../../../../seeds/manager/role_preset")
	if err != nil {
		t.Fatal(err)
	}
	db := openBefore(t, ingressPermissionsStep)
	var want []string
	for i, p := range presets {
		id := presetID(i + 1)
		mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, string(p.ScopeType), id)
		mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ($1, $2, $3)`, id, p.Name, string(p.ScopeType))
		mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id)
			VALUES ($1, $2, 'system', $3, $1, $1)`, id, p.Name, string(p.ScopeType))
		var bits int
		for _, item := range p.Permissions {
			if item.EntityType == "ingress" {
				bits |= int(item.Bit)
				continue
			}
			mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES ($1, $2, $3)`,
				id, item.EntityType, int16(item.Bit))
			mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission) VALUES ($1, $2, $3)`,
				id, item.EntityType, int16(item.Bit))
		}
		if bits != 0 {
			want = append(want, fmt.Sprintf("preset %s %d", p.Name, bits), fmt.Sprintf("role %s %d", p.Name, bits))
		}
	}
	mustUpThrough(t, db, ingressPermissionsStep)
	slices.Sort(want)
	wantText(t, db, strings.Join(want, "\n"), ingressBits)
}

// The rows of hand-made roles and presets.
func TestMigration0139HandMadeRolesGetIngressFromUpdateAndCreate(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressPermissionsStep)
	presets := []struct {
		n          int
		name       string
		scopeType  string
		scopeID    any
		entityType string
		bits       []int
	}{
		{1, "ops", "project", nil, "session", []int{2, 4}},
		{2, "viewer", "project", nil, "deployment", []int{1}},
		{3, "domain_admin", "domain", presetID(90), "deployment", []int{2}},
		{4, "project_member", "project", nil, "session", []int{2, 4}},
		{5, "domain_member", "domain", nil, "session", []int{1}},
	}
	for _, p := range presets {
		mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type, scope_id) VALUES ($1, $2, $3, $4)`, presetID(p.n), p.name, p.scopeType, p.scopeID)
		for _, bit := range p.bits {
			mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES ($1, $2, $3)`, presetID(p.n), p.entityType, bit)
		}
	}
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', $1)`, presetID(90))
	// name, preset, entity type, bit, whether every field.
	roles := []struct {
		name       string
		preset     any
		entityType string
		bits       []int
		allFields  bool
	}{
		{"both", nil, "session", []int{1, 2, 4}, true},
		{"both", nil, "deployment", []int{1, 2, 4}, true},
		{"deployment-update", nil, "deployment", []int{2}, true},
		{"session-create", nil, "session", []int{4}, true},
		{"field-update", nil, "session", []int{2}, false},
		{"other-type", nil, "vfolder", []int{2, 4}, true},
		{"reader", nil, "session", []int{1}, true},
		{"holds-ingress", nil, "deployment", []int{2}, true},
		{"holds-ingress", nil, "ingress", []int{1, 16}, true},
		{"of-ops", presetID(1), "session", []int{2}, true},
		{"member", presetID(4), "session", []int{2, 4}, true},
	}
	ids := map[string]string{}
	for _, r := range roles {
		id, ok := ids[r.name]
		if !ok {
			id = presetID(100 + len(ids))
			ids[r.name] = id
			mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id) VALUES ($1, $2, 'custom', 'project', $3, $4)`,
				id, r.name, presetID(90), r.preset)
		}
		for _, bit := range r.bits {
			mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, $4)`, id, r.entityType, bit, r.allFields)
		}
	}
	want := strings.Join([]string{
		"preset domain_admin 3", "preset ops 7", "preset project_member 7",
		"role both 7", "role deployment-update 3", "role holds-ingress 19",
		"role member 7", "role of-ops 3", "role session-create 4",
	}, "\n")

	mustUpThrough(t, db, ingressPermissionsStep)
	wantText(t, db, want, ingressBits)
	applyAgain(t, db, ingressPermissionsStep)
	wantText(t, db, want, ingressBits)
}

// A default member preset that an administrator gave UPDATE on sessions, and its role, keep the
// use of the apps.
func TestMigration0139AMemberPresetWithUpdateGetsIngressReadAndUpdate(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressPermissionsStep)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', $1)`, presetID(90))
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ($1, 'project_member', 'project')`, presetID(1))
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id)
		VALUES ($1, 'member', 'system', 'project', $2, $3)`, presetID(100), presetID(90), presetID(1))
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		SELECT $1, 'session', b.bit FROM (VALUES (2), (4)) AS b(bit)`, presetID(1))
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission)
		SELECT $1, 'session', b.bit FROM (VALUES (2), (4)) AS b(bit)`, presetID(100))
	mustUpThrough(t, db, ingressPermissionsStep)
	wantText(t, db, "preset project_member 7\nrole member 7", ingressBits)
}

// The queries of the upgrade guide for this file, in their order.
const (
	widenedQuery = iota
	leftOutQuery
)

// guideListed returns the lines a query of the upgrade guide for this file lists.
func guideListed(t *testing.T, db *sql.DB, which int) []string {
	t.Helper()
	guide, err := os.ReadFile("../../../../migrations/docs/upgrade.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(guide), "## Permissions `0139` widens")
	if !found {
		t.Fatal("the guide has no part for the file")
	}
	blocks := strings.Split(rest, "```sql\n")[1:]
	if len(blocks) <= which {
		t.Fatal("the guide has no query")
	}
	query, _, _ := strings.Cut(blocks[which], "```")
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), `SET LOCAL search_path = public`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var kind, id, name, reason string
		if err := rows.Scan(&kind, &id, &name, &reason); err != nil {
			t.Fatal(err)
		}
		out = append(out, kind+" "+name+": "+reason)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestMigration0139TheGuideListsTheRolesThatIngressPermissionsWiden(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressPermissionsStep)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', $1)`, presetID(90))
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES
		($1, 'project_admin', 'project'), ($2, 'domain_admin', 'domain'), ($3, 'user_owner', 'user'), ($4, 'ops', 'project')`,
		presetID(1), presetID(2), presetID(3), presetID(4))
	// project_admin keeps both, domain_admin lost the one of deployment, ops updates one type.
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		VALUES ($1, 'session', 2), ($1, 'deployment', 2), ($2, 'session', 2), ($3, 'session', 2), ($4, 'deployment', 2)`,
		presetID(1), presetID(2), presetID(3), presetID(4))
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id)
		VALUES ($1, 'admin-of-p', 'system', 'project', $4, $5), ($2, 'both', 'custom', 'project', $4, NULL), ($3, 'one', 'custom', 'project', $4, NULL)`,
		presetID(101), presetID(102), presetID(103), presetID(90), presetID(1))
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission)
		VALUES ($1, 'session', 2), ($1, 'deployment', 2), ($2, 'session', 2), ($2, 'deployment', 2), ($3, 'session', 2)`,
		presetID(101), presetID(102), presetID(103))
	const admin, one, lacks = "admin, opens the session apps of others", "UPDATE of one type, opens the apps of the other", "default preset without an UPDATE, gets every operation"
	want := []string{
		"role admin-of-p: " + admin,
		"role one: " + one,
		"role preset domain_admin: " + admin,
		"role preset domain_admin: " + lacks,
		"role preset ops: " + one,
		"role preset project_admin: " + admin,
		"role preset user_owner: " + lacks,
	}
	slices.Sort(want)
	if got := guideListed(t, db, widenedQuery); !slices.Equal(got, want) {
		t.Errorf("guide lists %q, want %q", got, want)
	}
}

// The queries run before the upgrade of a database of main too.
func TestMigration0139TheGuideQueryOfTheWidenedRolesRunsOnTheSchemaOfMain(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "initial_schema")
	for _, which := range []int{widenedQuery, leftOutQuery} {
		if got := guideListed(t, db, which); len(got) != 0 {
			t.Errorf("query %d lists %q on an empty database", which, got)
		}
	}
}

// The second query lists what gets no `ingress`: what it names gets none from the migration.
func TestMigration0139TheGuideListsWhatGetsNoIngressPermission(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressPermissionsStep)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', $1), ('session', $2), ('ingress', $3)`,
		presetID(90), presetID(91), presetID(92))
	mustExec(t, db, `INSERT INTO public.ingresses (id, entity_type, entity_id) VALUES ($1, 'session', $2)`, presetID(92), presetID(91))
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id)
		VALUES ($1, 'some-fields', 'custom', 'project', $3), ($2, 'every-field', 'custom', 'project', $3)`,
		presetID(101), presetID(102), presetID(90))
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
		VALUES ($1, 'session', 2, false), ($2, 'session', 2, false), ($2, 'deployment', 2, true)`, presetID(101), presetID(102))
	mustExec(t, db, `INSERT INTO public.entity_shares (id, recipient_email, target_entity_type, target_entity_id, permission_cap, status, expires_at)
		VALUES ($1, 'late@x', 'session', $3, 3, 'pending', '2000-01-01'), ($2, 'live@x', 'session', $3, 3, 'pending', NULL)`,
		presetID(111), presetID(112), presetID(91))
	want := []string{"role some-fields: UPDATE of some fields", "share session: expired offer"}
	if got := guideListed(t, db, leftOutQuery); !slices.Equal(got, want) {
		t.Errorf("guide lists %q, want %q", got, want)
	}
	mustUpThrough(t, db, ingressPermissionsStep)
	wantText(t, db, "role every-field 3", ingressBits)
	wantText(t, db, "live@x", `SELECT string_agg(recipient_email, ',') FROM public.entity_shares WHERE target_entity_type = 'ingress'`)
}

// A role that had the permissions of `model_deployment` only gets `ingress` after they become
// those of `deployment`.
func TestMigration0139ModelDeploymentPermissionsGiveIngress(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "model_deployments_as_deployments")
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', $1)`, presetID(1))
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id) VALUES ($1, 'model', 'custom', 'project', $1)`, presetID(1))
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission)
		SELECT $1, 'model_deployment', b.bit FROM (VALUES (2), (4)) AS b(bit)`, presetID(1))
	mustUpThrough(t, db, ingressPermissionsStep)
	wantText(t, db, "role model 7", ingressBits)
}

// shareRows is the shares of an ingress with what each holds on the permission graph.
const shareRows = `SELECT string_agg(line, E'\n' ORDER BY line COLLATE "C") FROM (
	SELECT concat_ws(' ', t.name, COALESCE(s.recipient_email, s.recipient_entity_type), s.permission_cap, s.status,
		to_char(s.expires_at AT TIME ZONE 'UTC', 'YYYY'),
		(SELECT string_agg(h.entity_type, ',' ORDER BY h.entity_type) FROM public.entity_memberships m
			JOIN public.virtual_entities h ON h.id = m.virtual_entity_id WHERE m.member_entity_id = n.id AND NOT m.capped),
		(SELECT string_agg(h.entity_type, ',' ORDER BY h.entity_type) FROM public.scope_bindings b
			JOIN public.virtual_entities h ON h.id = b.scope_entity_id WHERE b.virtual_entity_id = n.id)) AS line
	FROM public.entity_shares s
	JOIN ingress_names t ON t.id = s.target_entity_id
	LEFT JOIN public.virtual_entities n ON n.entity_type = 'entity_share' AND n.entity_id = s.id
	WHERE s.target_entity_type = 'ingress'
	UNION ALL
	SELECT concat_ws(' ', t.name, 'lent', m.capped, (SELECT sum(c.permission) FROM public.entity_membership_caps c WHERE c.membership_id = m.id))
	FROM public.entity_memberships m
	JOIN public.virtual_entities n ON n.id = m.member_entity_id AND n.entity_type = 'ingress'
	JOIN public.virtual_entities h ON h.id = m.virtual_entity_id AND h.entity_type = 'project'
	JOIN ingress_names t ON t.id = n.entity_id
) AS x`

// noticed returns db's database with the notices of its connections added to to.
func noticed(t *testing.T, db *sql.DB, to *[]string) *sql.DB {
	t.Helper()
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	var cfg *pgx.ConnConfig
	err = conn.Raw(func(c any) error {
		cfg = c.(*stdlib.Conn).Conn().Config()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *to = append(*to, n.Message) }
	out := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = out.Close() })
	return out
}

// Each live share of a target that may update it gives a share of each ingress of the target.
func TestMigration0139SharesOfATargetBecomeSharesOfItsIngresses(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressPermissionsStep)
	const project, deployment, bare, web, ssh = "0192a1b2-1390-7000-8000-0000000000d1", "0192a1b2-1390-7000-8000-0000000000d2",
		"0192a1b2-1390-7000-8000-0000000000d3", "0192a1b2-1390-7000-8000-0000000000e1", "0192a1b2-1390-7000-8000-0000000000e2"
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id)
		VALUES ('project', $1), ('deployment', $2), ('session', $3), ('ingress', $4), ('ingress', $5)`, project, deployment, bare, web, ssh)
	mustExec(t, db, `INSERT INTO public.ingresses (id, entity_type, entity_id) VALUES ($1, 'deployment', $3), ($2, 'deployment', $3)`, web, ssh, deployment)
	mustExec(t, db, fmt.Sprintf(`CREATE TABLE ingress_names AS SELECT v.id::uuid, v.name FROM (VALUES ('%s', 'web'), ('%s', 'ssh')) AS v(id, name)`, web, ssh))

	// Email recipients take each case; the accepted ones name a project.
	email := func(who, target, cap, status, expires string) {
		targetType, id := "deployment", deployment
		if target == "bare" {
			targetType, id = "session", bare
		}
		mustExec(t, db, `INSERT INTO public.entity_shares (recipient_email, target_entity_type, target_entity_id, permission_cap, status, expires_at)
			VALUES ($1, $2, $3, $4::smallint, $5, $6::timestamptz)`, who, targetType, id, sql.NullString{String: cap, Valid: cap != ""}, status,
			sql.NullString{String: expires, Valid: expires != ""})
	}
	email("all@x", "deployment", "", "pending", "")
	email("update@x", "deployment", "2", "pending", "2999-01-01 00:00:00+00")
	email("read@x", "deployment", "1", "pending", "")
	email("late@x", "deployment", "3", "pending", "2000-01-01 00:00:00+00")
	email("rejected@x", "deployment", "3", "rejected", "")
	email("canceled@x", "deployment", "3", "canceled", "")
	email("revoked@x", "deployment", "3", "revoked", "")
	email("bare@x", "bare", "3", "pending", "")
	email("held@x", "deployment", "3", "pending", "")
	mustExec(t, db, `INSERT INTO public.entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status)
		VALUES ('project', $1, 'deployment', $2, 3, 'accepted')`, project, deployment)
	// The one of held@x that the ssh ingress already has.
	mustExec(t, db, `INSERT INTO public.entity_shares (recipient_email, target_entity_type, target_entity_id, permission_cap, status)
		VALUES ('held@x', 'ingress', $1, 1, 'pending')`, ssh)

	var notices []string
	mustUpThrough(t, noticed(t, db, &notices), ingressPermissionsStep)

	const made = " 3 pending entity_share,ingress entity_share,ingress"
	want := []string{
		"ssh all@x" + made,
		"ssh held@x 1 pending",
		"ssh lent t 3",
		"ssh project 3 accepted entity_share,ingress entity_share,ingress",
		"ssh update@x 3 pending 2999 entity_share,ingress entity_share,ingress",
		"web all@x" + made,
		"web held@x" + made,
		"web lent t 3",
		"web project 3 accepted entity_share,ingress entity_share,ingress",
		"web update@x 3 pending 2999 entity_share,ingress entity_share,ingress",
	}
	wantText(t, db, strings.Join(want, "\n"), shareRows)
	notice := "added ingress: 0 role preset permissions, 0 role permissions, 7 entity shares; 1 shares of a target with no ingress were not moved"
	if !slices.Contains(notices, notice) {
		t.Errorf("notices = %q, want %q", notices, notice)
	}
	applyAgain(t, db, ingressPermissionsStep)
	wantText(t, db, strings.Join(want, "\n"), shareRows)
}

// A database without a role or a share gets no notice.
func TestMigration0139IngressPermissionsOfAnEmptyDatabaseSayNothing(t *testing.T) {
	t.Parallel()
	pool := migrationtest.NewFrom(t, migrationFiles(t, ingressPermissionsStep, false))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	var notices []string
	mustUpThrough(t, noticed(t, db, &notices), ingressPermissionsStep)
	if i := slices.IndexFunc(notices, func(n string) bool { return strings.HasPrefix(n, "added ingress") }); i >= 0 {
		t.Errorf("notice = %q, want none", notices[i])
	}
}
