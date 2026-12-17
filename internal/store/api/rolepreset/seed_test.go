package rolepresetstore_test

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// seedItems returns every operation of the first n entity types of the matrix.
func seedItems(n int) []rolepreset.PermissionItem {
	var out []rolepreset.PermissionItem
	for _, typ := range permission.EntityTypes() {
		if typ == permission.KernelGroup {
			continue
		}
		for _, bit := range permission.Bits() {
			out = append(out, rolepreset.PermissionItem{EntityType: typ, Bit: bit})
		}
		if len(out) >= n*len(permission.Bits()) {
			break
		}
	}
	return out
}

func (e env) countPermissionPresets(t *testing.T, id entity.RolePresetID) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM role_permission_presets WHERE role_preset_id = $1`, id.UUID()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A seed of more than permission.MaxItems permissions makes the preset with all of them, and a
// second run with the same input changes no row and no time.
func TestSeedMakesAPresetOfMoreThanTheLimitAndRunsAgainUnchanged(t *testing.T) {
	e := newEnv(t)
	items := seedItems(30)
	if len(items) <= permission.MaxItems {
		t.Fatalf("the test list has %d items, want more than %d", len(items), permission.MaxItems)
	}
	in := rolepreset.CreateInput{Name: "seeded-" + suffix(), ScopeType: entity.DomainKind{}.Type(), AutoAssign: true, Permissions: items}
	first, err := e.presets.Seed(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Created || first.Preset.Name != in.Name || !first.Preset.AutoAssign {
		t.Fatalf("first seed = %+v", first)
	}
	if n := e.countPermissionPresets(t, first.Preset.ID); n != len(items) {
		t.Fatalf("permission presets = %d, want %d", n, len(items))
	}
	second, err := e.presets.Seed(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if second.Created || second.Changed || second.Preset.ID != first.Preset.ID || !second.Preset.UpdatedAt.Equal(first.Preset.UpdatedAt) {
		t.Fatalf("second seed = %+v, want the same preset unchanged", second)
	}
	var presets int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM role_presets WHERE name = $1`, in.Name).Scan(&presets); err != nil {
		t.Fatal(err)
	}
	if presets != 1 || e.countPermissionPresets(t, first.Preset.ID) != len(items) {
		t.Fatalf("presets = %d, permission presets = %d", presets, e.countPermissionPresets(t, first.Preset.ID))
	}
}

// A seed makes a preset that exists equal to the seed: the fields, the permissions it drops and
// the ones it adds, and a soft deleted preset is ready again.
func TestSeedMakesAnExistingPresetEqualToTheSeed(t *testing.T) {
	e := newEnv(t)
	name := "seeded-" + suffix()
	old := rolepreset.CreateInput{Name: name, ScopeType: entity.ProjectKind{}.Type(), Permissions: seedItems(2)}
	made, err := e.presets.Create(e.admin, old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.presets.SoftDelete(e.admin, made.ID); err != nil {
		t.Fatal(err)
	}
	tmpl := "{{ scope.name }}-seeded"
	want := rolepreset.CreateInput{
		Name: name, ScopeType: entity.ProjectKind{}.Type(), RoleNameTemplate: &tmpl, AutoAssign: true, AutoAssignToOwner: true,
		Permissions: seedItems(3)[len(seedItems(1)):],
	}
	got, err := e.presets.Seed(t.Context(), want)
	if err != nil {
		t.Fatal(err)
	}
	if got.Created || !got.Changed || got.Preset.ID != made.ID {
		t.Fatalf("seed = %+v, want the preset %s changed", got, made.ID)
	}
	p := got.Preset
	if p.State != "ready" || p.RoleNameTemplate == nil || *p.RoleNameTemplate != tmpl || !p.AutoAssign || !p.AutoAssignToOwner {
		t.Fatalf("preset = %+v", p)
	}
	rows, err := e.pool.Query(t.Context(), `SELECT entity_type, permission FROM role_permission_presets WHERE role_preset_id = $1`, made.ID.UUID())
	if err != nil {
		t.Fatal(err)
	}
	have, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rolepreset.PermissionItem, error) {
		var it rolepreset.PermissionItem
		var bit int16
		err := r.Scan(&it.EntityType, &bit)
		it.Bit = rbac.Permission(bit)
		return it, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(have) != len(want.Permissions) {
		t.Fatalf("permission presets = %d, want %d", len(have), len(want.Permissions))
	}
	for _, it := range want.Permissions {
		if !slices.Contains(have, it) {
			t.Errorf("permission preset %+v is missing", it)
		}
	}
}

// A seed takes the checks of a create: a scope type outside the four and a pair outside the
// matrix are invalid input, and nothing is written.
func TestSeedRefusesWhatCreateRefuses(t *testing.T) {
	e := newEnv(t)
	for name, in := range map[string]rolepreset.CreateInput{
		"scope type global": {Name: "bad-" + suffix(), ScopeType: "global"},
		"unknown type": {Name: "bad-" + suffix(), ScopeType: entity.DomainKind{}.Type(),
			Permissions: []rolepreset.PermissionItem{{EntityType: "scope_admin", Bit: rbac.PermissionRead}}},
		"write on a metric": {Name: "bad-" + suffix(), ScopeType: entity.DomainKind{}.Type(),
			Permissions: []rolepreset.PermissionItem{{EntityType: permission.SessionMetric, Bit: rbac.PermissionUpdate}}},
	} {
		_, err := e.presets.Seed(t.Context(), in)
		if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
			t.Errorf("%s: kind = %v (%v), want InvalidInput", name, k, err)
		}
		var n int
		if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM role_presets WHERE name = $1`, in.Name).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: presets = %d (%v), want 0", name, n, err)
		}
	}
}

// A preset of the public scope type, made by Create or by Seed, has one role in the public
// singleton with its permissions, and a user the public roles are granted to reads the metric
// presets of the public scope.
func TestPublicPresetMakesTheRoleOfThePublicScope(t *testing.T) {
	e := newEnv(t)
	public := e.gate.PublicID()
	read := []rolepreset.PermissionItem{{EntityType: "metric_preset", Bit: rbac.PermissionRead}, {EntityType: "metric_preset_category", Bit: rbac.PermissionRead}}
	created, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "public-created-" + suffix(), ScopeType: rolepreset.PublicScopeType, AutoAssign: true, Permissions: read})
	if err != nil {
		t.Fatal(err)
	}
	seeded, err := e.presets.Seed(t.Context(), rolepreset.CreateInput{Name: "public-seeded-" + suffix(), ScopeType: rolepreset.PublicScopeType, AutoAssign: true, Permissions: read})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.presets.Seed(t.Context(), rolepreset.CreateInput{Name: seeded.Preset.Name, ScopeType: rolepreset.PublicScopeType, AutoAssign: true, Permissions: read}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []entity.RolePresetID{created.ID, seeded.Preset.ID} {
		var roles, perms int
		err := e.pool.QueryRow(t.Context(), `SELECT count(*), COALESCE(sum((SELECT count(*) FROM permissions p WHERE p.role_id = r.id)), 0)
			FROM roles r WHERE r.role_preset_id = $1 AND r.scope_type = $2 AND r.scope_id = $3 AND r.auto_assign`,
			id.UUID(), string(public.Type), public.UUID).Scan(&roles, &perms)
		if err != nil {
			t.Fatal(err)
		}
		if roles != 1 || perms != len(read) {
			t.Fatalf("preset %s: public roles = %d with %d permissions, want 1 with %d", id, roles, perms, len(read))
		}
	}

	u := e.user(t, e.domain(t))
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := pipeline.NewRoster(graph.New()).GrantScopeRoles(t.Context(), tx, public, u); err != nil {
		t.Fatal(err)
	}
	op := rbac.ScopeOp{Operation: rbac.Operation{EntityType: entity.MetricPresetKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "test_read_metric_presets", CodeOperation: errcode.Read}}
	if err := e.gate.Scope(userCtx(u), tx, op, []entity.RuntimeID{public}); err != nil {
		t.Fatalf("READ of the metric presets in the public scope: %v", err)
	}
}

// A public preset is stored as main stores it, with the type global and the id of the public
// singleton. A seed finds the row a migration left in that shape and makes no second preset and
// no second role, and a template change keeps the name public.
func TestSeedFindsThePublicPresetInTheShapeOfMain(t *testing.T) {
	e := newEnv(t)
	public := e.gate.PublicID()
	name := "public-main-" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_presets (name, scope_type, scope_id, auto_assign) VALUES ($1, $2, $3, false)`,
		name, string(public.Type), public.UUID); err != nil {
		t.Fatal(err)
	}
	in := rolepreset.CreateInput{Name: name, ScopeType: rolepreset.PublicScopeType, AutoAssign: true,
		Permissions: []rolepreset.PermissionItem{{EntityType: "metric_preset", Bit: rbac.PermissionRead}}}
	for range 2 {
		res, err := e.presets.Seed(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		if res.Created || res.Preset.ScopeType != public.Type || res.Preset.ScopeID == nil || *res.Preset.ScopeID != public.UUID || !res.Preset.AutoAssign {
			t.Fatalf("seed = %+v, want the row of main updated", res)
		}
	}
	var presets, roles int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM role_presets WHERE name = $1`, name).Scan(&presets); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM roles r JOIN role_presets p ON p.id = r.role_preset_id WHERE p.name = $1`, name).Scan(&roles); err != nil {
		t.Fatal(err)
	}
	if presets != 1 || roles != 1 {
		t.Fatalf("presets = %d, roles = %d, want 1 and 1", presets, roles)
	}
	tmpl := "{{ scope.name }}-members"
	in.RoleNameTemplate = &tmpl
	if _, err := e.presets.Seed(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	var roleName string
	if err := e.pool.QueryRow(t.Context(), `SELECT r.name FROM roles r JOIN role_presets p ON p.id = r.role_preset_id WHERE p.name = $1`, name).Scan(&roleName); err != nil {
		t.Fatal(err)
	}
	if roleName != "public-members" {
		t.Fatalf("role name = %q, want public-members", roleName)
	}
}
