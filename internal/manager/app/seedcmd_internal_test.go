package app

import (
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/manager/roleseed"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const repoRolePresetSeeds = "../../../seeds/manager/role_preset"

func TestSeedCommandRejectsAMissingOrUnknownSubcommand(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"load"}} {
		var out, errOut bytes.Buffer
		if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 2 {
			t.Fatalf("runSeed(%v) = %d, want 2", args, code)
		}
		if !strings.Contains(errOut.String(), seedUsage) || out.Len() != 0 {
			t.Fatalf("stdout = %q, stderr = %q", out.String(), errOut.String())
		}
	}
}

func TestSeedCommandNeedsTheDatabase(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	if code := runSeed(t.Context(), []string{"apply", "seeds/manager"}, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 2 {
		t.Fatalf("runSeed(apply) = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "invalid options") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

// The seed files of the repository pass the checks of a create: each preset has a scope type
// the API takes, and each permission is a pair of the matrix, in lists the limit allows.
func TestRolePresetSeedFilesOfTheRepositoryAreValid(t *testing.T) {
	t.Parallel()
	presets, err := roleseed.Read(repoRolePresetSeeds)
	if err != nil {
		t.Fatal(err)
	}
	scopes := map[string]string{}
	over := ""
	for _, in := range presets {
		if err := in.Validate(); err != nil {
			t.Errorf("%s: %v", in.Name, err)
		}
		scopes[in.Name] = string(in.ScopeType)
		for i := 0; i < len(in.Permissions); i += permission.MaxItems {
			list := in.Permissions[i:min(i+permission.MaxItems, len(in.Permissions))]
			if err := permission.ValidateItems(errcode.Create, toPermissionItems(list), 0); err != nil {
				t.Errorf("%s: %v", in.Name, err)
			}
		}
		if len(in.Permissions) > permission.MaxItems {
			over = in.Name
		}
	}
	want := map[string]string{
		"domain_admin": "domain", "domain_member": "domain", "project_admin": "project",
		"project_member": "project", "public_member": string(rolepreset.PublicScopeType), "user_owner": "user",
	}
	if len(scopes) != len(want) {
		t.Fatalf("presets = %v, want %v", scopes, want)
	}
	for name, scope := range want {
		if scopes[name] != scope {
			t.Errorf("%s: scope type %q, want %q", name, scopes[name], scope)
		}
	}
	if over == "" {
		t.Error("no preset has more permissions than one request takes")
	}
}

// The role of a user gives the user every operation on a credential, so a user makes the
// credential of its own scope (createCredential with its user id) and reads it back.
func TestUserOwnerSeedGivesEveryOperationOnACredential(t *testing.T) {
	t.Parallel()
	presets, err := roleseed.Read(repoRolePresetSeeds)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range presets {
		if in.Name != "user_owner" {
			continue
		}
		var got []rbac.Permission
		for _, p := range in.Permissions {
			if p.EntityType == "credential" {
				got = append(got, p.Bit)
			}
		}
		if len(got) != len(permission.Bits()) {
			t.Fatalf("user_owner credential bits = %v, want %v", got, permission.Bits())
		}
		return
	}
	t.Fatal("no user_owner preset")
}

func toPermissionItems(in []rolepreset.PermissionItem) []permission.Item {
	out := make([]permission.Item, len(in))
	for i, it := range in {
		out[i] = permission.Item{EntityType: it.EntityType, Bit: it.Bit}
	}
	return out
}

// A key the file format does not have, such as the old `id` or `scope`, is an error.
func TestRolePresetSeedFileRejectsAnUnknownKeyAndOperation(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"id":        "kind: role_preset\nversion: 1\nitems:\n  - id: 9ebf4f57-9e67-5631-997a-d2d79cc3815f\n    name: a\n    scope_type: domain\n",
		"scope":     "kind: role_preset\nversion: 1\nitems:\n  - name: a\n    scope_type: public\n    scope: public\n",
		"operation": "kind: role_preset\nversion: 1\nitems:\n  - name: a\n    scope_type: domain\n    permissions:\n      agent: [list]\n",
		"kind":      "kind: metric_preset\nversion: 1\nitems: []\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := roleseed.Read(dir); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// `manager seed apply` makes the role presets of the repository on an empty database with their
// permissions, a public preset gets its role, and a second run changes nothing.
func TestSeedCommandAppliesTheRolePresetsAndRunsAgainUnchanged(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	args := []string{"apply", "../../../seeds/manager", "-postgres-url", dbtest.URL(t, pool)}
	var out, errOut bytes.Buffer
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 {
		t.Fatalf("first run = %d: %s", code, errOut.String())
	}
	mp, err := readMetricPresetSeeds("../../../seeds/manager")
	if err != nil {
		t.Fatal(err)
	}
	// Migration 0047 makes three of the metric presets, so the run finds them.
	const migratedMetricPresets = 3
	newMetricRows := len(mp.categories) + len(mp.presets) - migratedMetricPresets
	if strings.Count(out.String(), "metric_preset ") < len(mp.presets) || strings.Count(out.String(), ": updated") != migratedMetricPresets {
		t.Fatalf("the category of the %d presets migration 0047 made is filled: %q", migratedMetricPresets, out.String())
	}
	out.Truncate(strings.Index(out.String(), "runtime_variant ")) // the runtime variant lines come last and have a test of their own
	if n := strings.Count(out.String(), "role_preset "); n != 6 || strings.Count(out.String(), ": created") != 6+4+newMetricRows {
		t.Fatalf("role preset lines = %d in %q, want 6, 4 allow list items and %d metric rows created", n, out.String(), newMetricRows)
	}
	count := func(q string) int {
		var n int
		if err := pool.QueryRow(t.Context(), q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	presets := count(`SELECT count(*) FROM role_presets`)
	perms := count(`SELECT count(*) FROM role_permission_presets`)
	if presets != 6 || perms == 0 {
		t.Fatalf("presets = %d, permission presets = %d", presets, perms)
	}
	if n := count(`SELECT count(*) FROM roles r JOIN role_presets p ON p.id = r.role_preset_id WHERE p.scope_type = 'global' AND p.scope_id IS NOT NULL AND r.auto_assign`); n != 1 {
		t.Fatalf("public roles = %d, want 1", n)
	}
	if n := count(`SELECT count(*) FROM role_permission_presets WHERE entity_type IN ('audit_log', 'transition_history', 'session_metric', 'agent_metric')`); n != 0 {
		t.Fatalf("permissions of removed types = %d, want 0", n)
	}
	// A project member reads no session of others, and so none of their metrics.
	if n := count(`SELECT count(*) FROM role_permission_presets rp JOIN role_presets p ON p.id = rp.role_preset_id
		WHERE p.name = 'project_member' AND rp.entity_type = 'session' AND rp.permission = 1`); n != 0 {
		t.Fatalf("session READ of project_member = %d, want 0", n)
	}
	out.Reset()
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 {
		t.Fatalf("second run = %d: %s", code, errOut.String())
	}
	out.Truncate(strings.Index(out.String(), "runtime_variant ")) // the runtime variant lines come last and have a test of their own
	if n := strings.Count(out.String(), ": unchanged"); n != 6+4+5+len(mp.categories)+len(mp.presets) || strings.Count(out.String(), ": created") != 0 {
		t.Fatalf("unchanged lines = %d in %q, want 6 presets, 4 definitions, 5 allow list items and every metric row", n, out.String())
	}
	if n := count(`SELECT count(*) FROM metric_presets`); n != len(mp.presets) {
		t.Fatalf("metric presets = %d, want %d", n, len(mp.presets))
	}
	if n := count(`SELECT count(*) FROM metric_preset_categories`); n != len(mp.categories) {
		t.Fatalf("metric preset categories = %d, want %d", n, len(mp.categories))
	}
	if n := count(`SELECT count(*) FROM metric_presets WHERE category_id IS NULL`); n != 0 {
		t.Fatalf("presets without a category = %d, want 0", n)
	}
	// A preset and a category are catalogs: they have no node.
	if n := count(`SELECT count(*) FROM virtual_entities WHERE entity_type IN ('metric_preset', 'metric_preset_category')`); n != 0 {
		t.Fatalf("metric preset nodes = %d, want 0", n)
	}
	if count(`SELECT count(*) FROM app_config_definitions`) != 4 || count(`SELECT count(*) FROM app_config_allow_list`) != 5 {
		t.Fatal("want 4 definitions and 5 allow list items")
	}
	if n := count(`SELECT count(*) FROM resource_slot_types WHERE slot_name = 'mem' AND number_format_binary`); n != 1 {
		t.Fatalf("binary mem slot types = %d, want 1", n)
	}
	for _, kind := range []string{"app_config_definition", "app_config_allow_list"} {
		if n := count(`SELECT count(*) FROM virtual_entities WHERE entity_type = '` + kind + `'`); n != map[string]int{"app_config_definition": 4, "app_config_allow_list": 5}[kind] {
			t.Fatalf("%s nodes = %d", kind, n)
		}
	}
	if count(`SELECT count(*) FROM role_presets`) != presets || count(`SELECT count(*) FROM role_permission_presets`) != perms {
		t.Fatal("a second run changed the rows")
	}
	assertPublicMemberReadsButCannotUpdate(t, pool, mp.presets[0].ID)
	// A preset migration 0047 made that was changed after it was made keeps its category column.
	deploymentCPU := "b50aa296-5077-475d-bedc-9a2933bd8678"
	if _, err := pool.Exec(t.Context(), `UPDATE metric_presets SET category_id = NULL, updated_at = created_at + interval '1 minute' WHERE id = $1`, deploymentCPU); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 || strings.Contains(out.String(), ": updated") {
		t.Fatalf("run after an operator change = %d: %q %s", code, out.String(), errOut.String())
	}
	if n := count(`SELECT count(*) FROM metric_presets WHERE category_id IS NULL`); n != 1 {
		t.Fatalf("presets without a category = %d, want the one an operator changed", n)
	}
	// A preset of the same name, metric name and category under another id is not made twice.
	moved := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(t.Context(), `UPDATE metric_presets SET id = $1 WHERE id = $2`, moved, mp.presets[0].ID.UUID()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 || !strings.Contains(out.String(), ": unchanged (id "+moved.String()+")") {
		t.Fatalf("run with a preset under another id = %d: %q %s", code, out.String(), errOut.String())
	}
	if n := count(`SELECT count(*) FROM metric_presets`); n != len(mp.presets) {
		t.Fatalf("metric presets = %d, want %d", n, len(mp.presets))
	}
	// A category of the same name under another id stops the run with both ids.
	dir := t.TempDir()
	copyRolePresetSeeds(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, "metric_preset_category"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := uuid.Must(uuid.NewV7())
	body := "kind: metric_preset_category\nversion: 1\nitems:\n  - id: " + other.String() + "\n    name: container\n"
	if err := os.WriteFile(filepath.Join(dir, "metric_preset_category", "a.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	code := runSeed(t.Context(), []string{"apply", dir, "-postgres-url", dbtest.URL(t, pool)}, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut})
	if code != 1 || !strings.Contains(errOut.String(), other.String()) || !strings.Contains(errOut.String(), "9a8382a2-73df-458f-ad40-a0797a9b0909") {
		t.Fatalf("category under another id = %d: %s", code, errOut.String())
	}
	// A preset of a category that neither the files nor the database have writes nothing.
	if err := os.MkdirAll(filepath.Join(dir, "metric_preset"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "metric_preset_category")); err != nil {
		t.Fatal(err)
	}
	preset := "kind: metric_preset\nversion: 1\nitems:\n  - id: " + uuid.Must(uuid.NewV7()).String() + "\n    name: orphan\n    metric_name: m\n    query_template: m\n    category_id: " + other.String() + "\n"
	if err := os.WriteFile(filepath.Join(dir, "metric_preset", "a.yaml"), []byte(preset), 0o600); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	code = runSeed(t.Context(), []string{"apply", dir, "-postgres-url", dbtest.URL(t, pool)}, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut})
	if code != 1 || !strings.Contains(errOut.String(), other.String()) || count(`SELECT count(*) FROM metric_presets WHERE name = 'orphan'`) != 0 {
		t.Fatalf("preset of an unknown category = %d: %s", code, errOut.String())
	}
	// A rank an operator changed stays.
	if _, err := pool.Exec(t.Context(), `UPDATE app_config_allow_list SET rank = 999 WHERE scope_type = 'user'`); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 {
		t.Fatalf("third run = %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "app_config_allow_list userConfig/user: unchanged") || count(`SELECT count(*) FROM app_config_allow_list WHERE rank = 999`) != 1 {
		t.Fatalf("third run = %q", out.String())
	}
}

// The app config seed files of the repository pass the checks of a create, and a key the file
// format does not have is an error.
func TestAppConfigSeedFilesOfTheRepositoryAreValid(t *testing.T) {
	t.Parallel()
	seeds, err := readAppConfigSeeds("../../../seeds/manager")
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds.definitions) != 4 || len(seeds.allowList) != 5 {
		t.Fatalf("definitions = %d, allow list items = %d, want 4 and 5", len(seeds.definitions), len(seeds.allowList))
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "app_config_allow_list"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "kind: app_config_allow_list\nversion: 1\nitems:\n  - config_name: a\n    scope_type: user\n    rnak: 1\n"
	if err := os.WriteFile(filepath.Join(dir, "app_config_allow_list", "a.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAppConfigSeeds(dir); err == nil {
		t.Error("an unknown key is no error")
	}
}

func TestSeedCommandReadsTheDirectoryAfterTheFlagsAndRejectsExtraArguments(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	p := seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}
	if code := runSeed(t.Context(), []string{"apply", "-h"}, p); code != 0 || !strings.Contains(errOut.String(), seedUsage) {
		t.Fatalf("-h = %d, stderr = %q, want 0 with the usage", code, errOut.String())
	}
	errOut.Reset()
	if code := runSeed(t.Context(), []string{"apply", "-postgres-url", "postgres://x", "a", "b"}, p); code != 2 || !strings.Contains(errOut.String(), "unexpected arguments") {
		t.Fatalf("two directories = %d, stderr = %q", code, errOut.String())
	}
	errOut.Reset()
	dir := t.TempDir()
	if code := runSeed(t.Context(), []string{"apply", dir, "-postgres-url", "postgres://x", "other"}, p); code != 2 || !strings.Contains(errOut.String(), "unexpected arguments") {
		t.Fatalf("directory before and after = %d, stderr = %q", code, errOut.String())
	}
	errOut.Reset()
	if code := runSeed(t.Context(), []string{"apply", "-postgres-url", "postgres://x", dir}, p); code != 1 || !strings.Contains(errOut.String(), dir) {
		t.Fatalf("directory after the flags = %d, stderr = %q, want it read (no .yaml file there)", code, errOut.String())
	}
}

// A preset that fails the checks of a create stops the command before the database is opened.
func TestSeedCommandChecksEveryPresetBeforeItOpensTheDatabase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "role_preset"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "kind: role_preset\nversion: 1\nitems:\n  - name: a\n    scope_type: domain\n  - name: b\n    scope_type: domain\n    permissions:\n      agent: [read, read]\n"
	if err := os.WriteFile(filepath.Join(dir, "role_preset", "a.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := runSeed(t.Context(), []string{"apply", dir, "-postgres-url", "postgres://nobody@127.0.0.1:1/none"}, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut})
	if code != 1 || !strings.Contains(errOut.String(), "role_preset b") || !strings.Contains(errOut.String(), "twice") || out.Len() != 0 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out.String(), errOut.String())
	}
}

// The metric preset seed files of the repository pass the checks of a create, and a key the file
// format does not have, a template that does not parse and a kind that is not the directory's are
// errors.
func TestMetricPresetSeedFilesOfTheRepositoryAreValid(t *testing.T) {
	t.Parallel()
	seeds, err := readMetricPresetSeeds("../../../seeds/manager")
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds.categories) == 0 || len(seeds.presets) == 0 {
		t.Fatalf("categories = %d, presets = %d, want some of each", len(seeds.categories), len(seeds.presets))
	}
	const head = "kind: metric_preset\nversion: 1\nitems:\n  - id: ff5df9a1-e92d-4636-af73-eb491d5aeaca\n    name: a\n    metric_name: m\n"
	for name, body := range map[string]string{
		"unknown key":      head + "    query_template: m\n    rnak: 1\n",
		"bad template":     head + "    query_template: m{${{unknown}}}\n",
		"bad target type":  head + "    query_template: m\n    target_type: node\n",
		"bad id":           strings.Replace(head, "ff5df9a1-e92d-4636-af73-eb491d5aeaca", "x", 1) + "    query_template: m\n",
		"other kind":       strings.Replace(head, "kind: metric_preset", "kind: role_preset", 1) + "    query_template: m\n",
		"jinja expression": head + "    query_template: m{${{labels}}}{% x %}\n",
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "metric_preset"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "metric_preset", "a.yaml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readMetricPresetSeeds(dir); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "metric_preset_category"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "kind: metric_preset_category\nversion: 1\nitems:\n  - id: 9a8382a2-73df-458f-ad40-a0797a9b0909\n    name: a\n    colour: red\n"
	if err := os.WriteFile(filepath.Join(dir, "metric_preset_category", "a.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readMetricPresetSeeds(dir); err == nil {
		t.Error("a category with an unknown key is no error")
	}
}

// A user with the public_member role only reads a seeded preset and cannot update it.
func assertPublicMemberReadsButCannotUpdate(t *testing.T, pool *pgxpool.Pool, id entity.MetricPresetID) {
	t.Helper()
	ctx := t.Context()
	var role uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT r.id FROM roles r JOIN role_presets p ON p.id = r.role_preset_id WHERE p.name = 'public_member'`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	// The users table is outside the graph, so the foreign key of the relation is dropped.
	if _, err := pool.Exec(ctx, `ALTER TABLE role_user_relations DROP CONSTRAINT IF EXISTS fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := metricpresetstore.New(metricpresetstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		Queries:  metricpresetservice.Parser{},
	})
	if err != nil {
		t.Fatal(err)
	}
	actx := requestctx.WithRequestID(ctx, "request-1")
	actx = requestctx.WithClientIP(actx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: rbac.User}
	actx = requestctx.WithActor(actx, requestctx.UserActor(u, u))
	if _, err := store.Get(actx, id); err != nil {
		t.Fatalf("a public member reads a seeded preset: %v", err)
	}
	if _, err := store.Update(actx, id, metricpreset.UpdateInput{Name: patch.Set("renamed")}); err == nil {
		t.Fatal("a public member updated a seeded preset")
	}
}

// Two items of the seed files with one id are an error.
func TestMetricPresetSeedFilesRejectADuplicateId(t *testing.T) {
	t.Parallel()
	const id = "ff5df9a1-e92d-4636-af73-eb491d5aeaca"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "metric_preset"), 0o755); err != nil {
		t.Fatal(err)
	}
	preset := "kind: metric_preset\nversion: 1\nitems:\n  - id: " + id + "\n    name: a\n    metric_name: m\n    query_template: m\n"
	if err := os.WriteFile(filepath.Join(dir, "metric_preset", "a.yaml"), []byte(preset), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "metric_preset", "b.yaml"), []byte(strings.Replace(preset, "name: a", "name: b", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readMetricPresetSeeds(dir); err == nil || !strings.Contains(err.Error(), id) {
		t.Fatalf("a duplicate preset id: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "metric_preset_category"), 0o755); err != nil {
		t.Fatal(err)
	}
	category := "kind: metric_preset_category\nversion: 1\nitems:\n  - id: " + id + "\n    name: a\n  - id: " + id + "\n    name: b\n"
	if err := os.WriteFile(filepath.Join(dir, "metric_preset_category", "a.yaml"), []byte(category), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "metric_preset", "b.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := readMetricPresetSeeds(dir); err == nil || !strings.Contains(err.Error(), id) {
		t.Fatalf("a duplicate category id: %v", err)
	}
}

// copyRolePresetSeeds copies the role preset files of the repository into dir, since the command
// needs the directory.
func copyRolePresetSeeds(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, roleseed.Kind), 0o755); err != nil {
		t.Fatal(err)
	}
	names, err := filepath.Glob(filepath.Join(repoRolePresetSeeds, "*.yaml"))
	if err != nil || len(names) == 0 {
		t.Fatalf("role preset files: %v, %d", err, len(names))
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, roleseed.Kind, filepath.Base(name)), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
