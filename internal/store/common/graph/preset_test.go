package graph_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type presetSpec struct {
	name       string
	template   *string
	scopeType  string
	scopeID    *uuid.UUID
	autoAssign bool
	perms      map[string][]int16
}

func addPreset(t *testing.T, pool *pgxpool.Pool, sp presetSpec) uuid.UUID {
	t.Helper()
	id := queryOne[uuid.UUID](t, pool,
		`INSERT INTO role_presets (name, role_name_template, scope_type, scope_id, auto_assign)
		 VALUES ($1, $2, $3, $4, $5) RETURNING id`, sp.name, sp.template, sp.scopeType, sp.scopeID, sp.autoAssign)
	for entityType, bits := range sp.perms {
		for _, bit := range bits {
			if _, err := pool.Exec(t.Context(),
				`INSERT INTO role_permission_presets (role_preset_id, entity_type, permission) VALUES ($1, $2, $3)`,
				id, entityType, bit); err != nil {
				t.Fatal(err)
			}
		}
	}
	return id
}

type roleRow struct {
	name       string
	source     string
	status     string
	autoAssign bool
	presetID   *uuid.UUID
	scopeType  string
	scopeID    uuid.UUID
	id         uuid.UUID
}

func rolesOf(t *testing.T, pool *pgxpool.Pool) []roleRow {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		`SELECT id, name, source, state, auto_assign, role_preset_id, scope_type, scope_id FROM roles ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (roleRow, error) {
		var v roleRow
		err := r.Scan(&v.id, &v.name, &v.source, &v.status, &v.autoAssign, &v.presetID, &v.scopeType, &v.scopeID)
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func provisionWithRoles(t *testing.T, pool *pgxpool.Pool, id entity.RuntimeID, name string) error {
	t.Helper()
	return inTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
			return err
		}
		return graph.New().ProvisionPresetRoles(t.Context(), tx, id, graph.RoleTemplate{ScopeName: name})
	})
}

func TestProvisionPresetRolesWritesRoleNodeOwnGovernAndPermissions(t *testing.T) {
	pool := newPool(t)
	id := domainID()
	presetID := addPreset(t, pool, presetSpec{name: "admin", scopeType: "domain", autoAssign: true, perms: map[string][]int16{
		"domain":  {1, 2},
		"project": {1},
	}})
	if err := provisionWithRoles(t, pool, id, "default"); err != nil {
		t.Fatal(err)
	}

	roles := rolesOf(t, pool)
	if len(roles) != 1 {
		t.Fatalf("roles = %d, want 1", len(roles))
	}
	r := roles[0]
	wantName := "admin-" + id.UUID.String()[:8]
	if r.name != wantName || r.source != "system" || r.status != "ready" || !r.autoAssign ||
		r.presetID == nil || *r.presetID != presetID || r.scopeType != "domain" || r.scopeID != id.UUID {
		t.Errorf("role = %+v, want name %s, system, ready, auto_assign, preset %s, scope domain %s", r, wantName, presetID, id.UUID)
	}

	// The role is provisioned and created in the entity.
	roleNode := nodeOf(t, pool, entity.RuntimeID{Type: "role", UUID: r.id})
	scopeNode := nodeOf(t, pool, id)
	if capped, ok := membership(t, pool, roleNode, roleNode); !ok || capped {
		t.Error("role self own is missing")
	}
	if !binding(t, pool, roleNode, roleNode) {
		t.Error("role self govern is missing")
	}
	if capped, ok := membership(t, pool, scopeNode, roleNode); !ok || capped {
		t.Error("the scope does not own the role")
	}
	if !binding(t, pool, roleNode, scopeNode) {
		t.Error("the scope does not govern the role")
	}

	got := map[string]int{}
	rows, err := pool.Query(t.Context(), `SELECT entity_type, permission, all_fields FROM permissions WHERE role_id = $1`, r.id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			entityType string
			bit        int
			allFields  bool
		)
		if err := rows.Scan(&entityType, &bit, &allFields); err != nil {
			t.Fatal(err)
		}
		if !allFields {
			t.Errorf("permission %s/%d is not on all fields", entityType, bit)
		}
		got[entityType] += bit
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["domain"] != 3 || got["project"] != 1 {
		t.Errorf("permissions = %v, want domain 1+2 and project 1", got)
	}
}

func TestProvisionPresetRolesSelectsPresets(t *testing.T) {
	pool := newPool(t)
	id, otherScope := domainID(), uuid.Must(uuid.NewV7())
	addPreset(t, pool, presetSpec{name: "all", scopeType: "domain", perms: map[string][]int16{"domain": {1}}})
	addPreset(t, pool, presetSpec{name: "this", scopeType: "domain", scopeID: &id.UUID, perms: map[string][]int16{"domain": {1}}})
	addPreset(t, pool, presetSpec{name: "elsewhere", scopeType: "domain", scopeID: &otherScope, perms: map[string][]int16{"domain": {1}}})
	addPreset(t, pool, presetSpec{name: "project-only", scopeType: "project", perms: map[string][]int16{"domain": {1}}})
	deleted := addPreset(t, pool, presetSpec{name: "deleted", scopeType: "domain", perms: map[string][]int16{"domain": {1}}})
	if _, err := pool.Exec(t.Context(), `UPDATE role_presets SET state = 'deleted', deleted_at = now() WHERE id = $1`, deleted); err != nil {
		t.Fatal(err)
	}
	if err := provisionWithRoles(t, pool, id, "d"); err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, r := range rolesOf(t, pool) {
		names = append(names, strings.TrimSuffix(r.name, "-"+id.UUID.String()[:8]))
	}
	if strings.Join(names, ",") != "all,this" {
		t.Errorf("roles = %v, want all and this", names)
	}
}

func TestProvisionPresetRolesWithoutPreset(t *testing.T) {
	pool := newPool(t)
	empty := domainID()
	if err := provisionWithRoles(t, pool, empty, "d"); err != nil {
		t.Fatal(err)
	}
	if got := countOf(t, pool, "roles"); got != 0 {
		t.Fatalf("roles = %d, want 0 without a preset", got)
	}
	addPreset(t, pool, presetSpec{name: "one", scopeType: "domain", perms: map[string][]int16{"domain": {4}}})
	id := domainID()
	if err := provisionWithRoles(t, pool, id, "d"); err != nil {
		t.Fatal(err)
	}
	if got := queryOne[int](t, pool, `SELECT count(*) FROM permissions`); got != 1 {
		t.Errorf("permissions = %d, want 1", got)
	}
}

func TestProvisionPresetRolesNames(t *testing.T) {
	long := strings.Repeat("a", 70)
	tests := []struct {
		name     string
		template *string
		scope    string
		want     func(id uuid.UUID) string
	}{
		{"scope name", new("{{ scope.name }} admin"), "dev", func(uuid.UUID) string { return "dev admin" }},
		{"scope type and id", new("{{scope.type}}:{{ scope.id }}"), "dev", func(id uuid.UUID) string { return "domain:" + id.String() }},
		{"trimmed", new("  {{ scope.name }}  "), "dev", func(uuid.UUID) string { return "dev" }},
		{"cut to 64", new("{{ scope.name }}"), long, func(uuid.UUID) string { return long[:64] }},
		{"empty renders the fallback", new("{{ scope.name }}"), "", func(id uuid.UUID) string { return "domain-" + id.String()[:8] + "-role" }},
		{"unknown variable falls back", new("{{ scope.owner }}"), "dev", func(id uuid.UUID) string { return "domain-" + id.String()[:8] + "-role" }},
		{"other syntax falls back", new("{% if x %}a{% endif %}"), "dev", func(id uuid.UUID) string { return "domain-" + id.String()[:8] + "-role" }},
		{"no template cuts the preset name", nil, "dev", func(id uuid.UUID) string { return long[:55] + "-" + id.String()[:8] }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := newPool(t)
			id := domainID()
			presetName := "p"
			if tt.template == nil {
				presetName = long[:60]
			}
			addPreset(t, pool, presetSpec{name: presetName, template: tt.template, scopeType: "domain"})
			if err := provisionWithRoles(t, pool, id, tt.scope); err != nil {
				t.Fatal(err)
			}
			roles := rolesOf(t, pool)
			if len(roles) != 1 {
				t.Fatalf("roles = %d, want 1", len(roles))
			}
			if want := tt.want(id.UUID); roles[0].name != want {
				t.Errorf("name = %q, want %q", roles[0].name, want)
			}
		})
	}
}

func TestProvisionPresetRolesTwiceIsConflict(t *testing.T) {
	pool := newPool(t)
	id := domainID()
	addPreset(t, pool, presetSpec{name: "admin", scopeType: "domain"})
	if err := provisionWithRoles(t, pool, id, "d"); err != nil {
		t.Fatal(err)
	}
	err := inTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionPresetRoles(t.Context(), tx, id, graph.RoleTemplate{})
	})
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("got %v, want Conflict (uq_roles_preset_scope)", err)
	}
}

// ProvisionPresetRole makes the role of a preset whose scope type is not the type of the scope,
// with the permissions of the preset, once: a second call and a soft deleted preset make no role.
func TestProvisionPresetRoleMakesTheRoleOnceWhateverTheScopeType(t *testing.T) {
	pool := newPool(t)
	scope := domainID()
	preset := addPreset(t, pool, presetSpec{name: "public_member", scopeType: "public", autoAssign: true, perms: map[string][]int16{"domain": {1}}})
	deleted := addPreset(t, pool, presetSpec{name: "deleted", scopeType: "public"})
	if _, err := pool.Exec(t.Context(), `UPDATE role_presets SET state = 'deleted', deleted_at = now() WHERE id = $1`, deleted); err != nil {
		t.Fatal(err)
	}
	if err := inTx(t, pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, scope) }); err != nil {
		t.Fatal(err)
	}
	provision := func(id uuid.UUID) error {
		return inTx(t, pool, func(tx pgx.Tx) error {
			ps := graph.PresetScope{Preset: entity.RolePresetID(entity.NewID[entity.RolePresetKind](id)), Scope: scope}
			return graph.New().ProvisionPresetRole(t.Context(), tx, ps, graph.RoleTemplate{ScopeName: "public"})
		})
	}
	for range 2 {
		if err := provision(preset); err != nil {
			t.Fatal(err)
		}
	}
	roles := rolesOf(t, pool)
	if len(roles) != 1 || !roles[0].autoAssign || roles[0].scopeType != string(scope.Type) || roles[0].scopeID != scope.UUID ||
		roles[0].presetID == nil || *roles[0].presetID != preset {
		t.Fatalf("roles = %+v, want one auto assigned role of the preset in the scope", roles)
	}
	if n := queryOne[int](t, pool, `SELECT count(*) FROM permissions WHERE role_id = $1`, roles[0].id); n != 1 {
		t.Errorf("permissions = %d, want 1", n)
	}
	if err := provision(deleted); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a soft deleted preset: got %v, want NotFound", err)
	}
}
