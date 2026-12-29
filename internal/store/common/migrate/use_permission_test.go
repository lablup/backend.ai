package migrate_test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/manager/roleseed"
	"github.com/lablup/backend.ai/migrations"
)

const usePermissionStep = "use_permission"

// useState is every stored permission as one line: the bits of each row owner and type.
const useState = `SELECT string_agg(line, E'\n' ORDER BY line) FROM (
	SELECT 'preset ' || rp.name || ' ' || x.entity_type || ' ' || sum(x.permission) AS line
	FROM public.role_permission_presets x JOIN public.role_presets rp ON rp.id = x.role_preset_id GROUP BY rp.name, x.entity_type
	UNION ALL
	SELECT 'role ' || r.name || ' ' || x.entity_type || ' ' || sum(x.permission)
	FROM public.permissions x JOIN public.roles r ON r.id = x.role_id GROUP BY r.name, x.entity_type
	UNION ALL
	SELECT 'cap ' || n.entity_type || ' ' || sum(c.permission)
	FROM public.entity_membership_caps c
	JOIN public.entity_memberships m ON m.id = c.membership_id
	JOIN public.virtual_entities n ON n.id = m.member_entity_id GROUP BY n.entity_type, m.id
	UNION ALL
	SELECT 'share ' || recipient_email || ' ' || target_entity_type || ' ' || COALESCE(permission_cap::text, 'all') FROM public.entity_shares
	UNION ALL
	SELECT 'binding ' || n.entity_type || ' ' || COALESCE(b.permission_cap::text, 'all')
	FROM public.scope_bindings b JOIN public.virtual_entities n ON n.id = b.virtual_entity_id WHERE n.entity_type IN ('session', 'vfolder')
) AS s`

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

func TestUseIsAddedToWhatHasUpdate(t *testing.T) {
	t.Parallel()
	db := openBefore(t, usePermissionStep)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES
		('0192a1b2-1170-7000-8000-0000000000b1', 'domain_admin', 'domain'),
		('0192a1b2-1170-7000-8000-0000000000b2', 'project_admin', 'project'),
		('0192a1b2-1170-7000-8000-0000000000b3', 'ops', 'project')`)
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		SELECT p.id, t.type, b.bit FROM public.role_presets p
		CROSS JOIN (VALUES ('session'), ('deployment'), ('vfolder')) AS t(type)
		CROSS JOIN (VALUES (1), (2)) AS b(bit) WHERE p.id::text LIKE '0192a1b2-1170-%'`)
	mustExec(t, db, `INSERT INTO public.virtual_entities (id, entity_type, entity_id) VALUES
		('0192a1b2-1170-7000-8000-0000000000e1', 'project', '0192a1b2-1170-7000-8000-0000000000d1'),
		('0192a1b2-1170-7000-8000-0000000000e2', 'session', '0192a1b2-1170-7000-8000-0000000000d2'),
		('0192a1b2-1170-7000-8000-0000000000e3', 'vfolder', '0192a1b2-1170-7000-8000-0000000000d3')`)
	// A role of each preset, a role no preset made, one that only reads and creates, and one
	// whose UPDATE is limited to some fields.
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id)
		SELECT ('0192a1b2-1170-7000-8000-0000000000c' || v.n)::uuid, v.name, 'custom', 'project', '0192a1b2-1170-7000-8000-0000000000d1', v.preset::uuid
		FROM (VALUES (1, 'da', '0192a1b2-1170-7000-8000-0000000000b1'), (2, 'pa', '0192a1b2-1170-7000-8000-0000000000b2'),
			(3, 'ops', '0192a1b2-1170-7000-8000-0000000000b3'), (4, 'custom', NULL), (5, 'reader', NULL), (6, 'limited', NULL)) AS v(n, name, preset)`)
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
		SELECT r.id, t.type, b.bit, r.name <> 'limited' FROM public.roles r
		CROSS JOIN (VALUES ('session'), ('deployment'), ('vfolder')) AS t(type)
		CROSS JOIN (VALUES (1), (2), (4)) AS b(bit)
		WHERE r.name IN ('da', 'pa', 'ops', 'custom', 'limited') AND (r.name <> 'limited' OR b.bit < 4)
		UNION ALL SELECT r.id, t.type, b.bit, true FROM public.roles r
		CROSS JOIN (VALUES ('session'), ('deployment')) AS t(type) CROSS JOIN (VALUES (1), (4)) AS b(bit) WHERE r.name = 'reader'`)
	mustExec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES
		('0192a1b2-1170-7000-8000-0000000000e1', '0192a1b2-1170-7000-8000-0000000000e2', true),
		('0192a1b2-1170-7000-8000-0000000000e1', '0192a1b2-1170-7000-8000-0000000000e3', true)`)
	mustExec(t, db, `INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
		SELECT m.id, b.bit, true FROM public.entity_memberships m CROSS JOIN (VALUES (1), (2)) AS b(bit)
		WHERE m.virtual_entity_id = '0192a1b2-1170-7000-8000-0000000000e1'`)
	mustExec(t, db, `INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES
		('0192a1b2-1170-7000-8000-0000000000e2', '0192a1b2-1170-7000-8000-0000000000e1', 3),
		('0192a1b2-1170-7000-8000-0000000000e3', '0192a1b2-1170-7000-8000-0000000000e1', 1)`)
	mustExec(t, db, `WITH shares AS (
			SELECT v.email, v.type, public.uuid_generate_v7() AS id, v.cap::smallint AS cap, v.status
			FROM (VALUES ('a@x', 'session', '3', 'pending'), ('b@x', 'deployment', '2', 'pending'), ('c@x', 'vfolder', '3', 'pending'),
				('d@x', 'session', '1', 'pending'), ('e@x', 'deployment', NULL, 'pending'), ('f@x', 'session', '3', 'revoked')) AS v(email, type, cap, status)
		), nodes AS (
			INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT type, id FROM shares
		)
		INSERT INTO public.entity_shares (recipient_email, target_entity_type, target_entity_id, permission_cap, status)
		SELECT email, type, id, cap, status FROM shares`)

	mustUpThrough(t, db, usePermissionStep)
	want := []string{
		"binding session 35", "binding vfolder 1",
		"cap session 35", "cap vfolder 3",
		"preset domain_admin deployment 35", "preset domain_admin session 3", "preset domain_admin vfolder 3",
		"preset ops deployment 35", "preset ops session 35", "preset ops vfolder 3",
		"preset project_admin deployment 35", "preset project_admin session 3", "preset project_admin vfolder 3",
		"role custom deployment 39", "role custom session 39", "role custom vfolder 7",
		"role da deployment 39", "role da session 7", "role da vfolder 7",
		"role limited deployment 3", "role limited session 3", "role limited vfolder 3",
		"role ops deployment 39", "role ops session 39", "role ops vfolder 7",
		"role pa deployment 39", "role pa session 7", "role pa vfolder 7",
		"role reader deployment 5", "role reader session 5",
		"share a@x session 35", "share b@x deployment 34", "share c@x vfolder 3",
		"share d@x session 1", "share e@x deployment all", "share f@x session 3",
	}
	wantText(t, db, strings.Join(want, "\n"), useState)
	applyAgain(t, db, usePermissionStep)
	wantText(t, db, strings.Join(want, "\n"), useState)
}

// A database upgraded from presets without USE holds the bits the seed files give a new one.
func TestUpgradedDefaultRolesMatchTheSeeds(t *testing.T) {
	t.Parallel()
	presets, err := roleseed.Read("../../../../seeds/manager/role_preset")
	if err != nil {
		t.Fatal(err)
	}
	db := openBefore(t, usePermissionStep)
	var want []string
	for i, p := range presets {
		id := fmt.Sprintf("0192a1b2-1170-7000-8000-%012d", i+1)
		if !slices.ContainsFunc(p.Permissions, func(it rolepreset.PermissionItem) bool {
			return it.EntityType == "session" || it.EntityType == "deployment"
		}) {
			continue
		}
		mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, string(p.ScopeType), id)
		mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ($1, $2, $3)`, id, p.Name, string(p.ScopeType))
		mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id)
			VALUES ($1, $2, 'system', $3, $1, $1)`, id, p.Name, string(p.ScopeType))
		bits := map[string]rbac.Permission{}
		for _, item := range p.Permissions {
			bits[item.EntityType] |= item.Bit
			if item.Bit == rbac.PermissionUse {
				continue
			}
			mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES ($1, $2, $3)`,
				id, item.EntityType, int16(item.Bit))
			mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission) VALUES ($1, $2, $3)`,
				id, item.EntityType, int16(item.Bit))
		}
		for _, entityType := range []string{"deployment", "session"} {
			if bits[entityType] != 0 {
				want = append(want, fmt.Sprintf("%s %s %d %d", p.Name, entityType, bits[entityType], bits[entityType]))
			}
		}
	}
	mustUpThrough(t, db, usePermissionStep)
	got := queryText(t, db, `SELECT string_agg(rp.name || ' ' || x.entity_type || ' ' || x.bits || ' ' || y.bits, E'\n')
		FROM (SELECT role_preset_id, entity_type, sum(permission) AS bits FROM public.role_permission_presets GROUP BY 1, 2) AS x
		JOIN (SELECT role_id, entity_type, sum(permission) AS bits FROM public.permissions GROUP BY 1, 2) AS y
			ON y.role_id = x.role_preset_id AND y.entity_type = x.entity_type
		JOIN public.role_presets rp ON rp.id = x.role_preset_id
		WHERE x.entity_type IN ('deployment', 'session')`)
	rows := strings.Split(got, "\n")
	slices.Sort(rows)
	slices.Sort(want)
	if !slices.Equal(rows, want) {
		t.Errorf("upgraded presets and roles = %q, want %q", rows, want)
	}
}
