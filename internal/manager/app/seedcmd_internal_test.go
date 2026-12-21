package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
)

const repoRolePresetSeeds = "../../../seeds/manager/role_preset"

func TestSeedCommandRejectsAMissingOrUnknownSubcommand(t *testing.T) {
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
	presets, err := readRolePresetSeeds(repoRolePresetSeeds)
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
	presets, err := readRolePresetSeeds(repoRolePresetSeeds)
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
		if _, err := readRolePresetSeeds(dir); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// `manager seed apply` makes the role presets of the repository on an empty database with their
// permissions, a public preset gets its role, and a second run changes nothing.
func TestSeedCommandAppliesTheRolePresetsAndRunsAgainUnchanged(t *testing.T) {
	pool := dbtest.New(t)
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
	out.Reset()
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 {
		t.Fatalf("second run = %d: %s", code, errOut.String())
	}
	if n := strings.Count(out.String(), ": unchanged"); n != 6+3+4+len(mp.categories)+len(mp.presets) || strings.Count(out.String(), ": created") != 0 {
		t.Fatalf("unchanged lines = %d in %q, want 6 presets, 3 definitions, 4 allow list items and every metric row", n, out.String())
	}
	if n := count(`SELECT count(*) FROM metric_presets`); n != len(mp.presets) {
		t.Fatalf("metric presets = %d, want %d", n, len(mp.presets))
	}
	if n := count(`SELECT count(*) FROM metric_preset_categories`); n != len(mp.categories) {
		t.Fatalf("metric preset categories = %d, want %d", n, len(mp.categories))
	}
	// Each preset and category has its node in the public scope, so a signed-in user reads them.
	for _, kind := range []string{"metric_preset", "metric_preset_category"} {
		q := `SELECT count(*) FROM virtual_entities node
		JOIN entity_memberships m ON m.member_entity_id = node.id
		JOIN virtual_entities scope ON scope.id = m.virtual_entity_id AND scope.entity_type = 'global'
		JOIN global_entities pub ON pub.id = scope.entity_id AND pub.name = 'public'
		WHERE node.entity_type = '` + kind + `'`
		want := map[string]int{"metric_preset": len(mp.presets), "metric_preset_category": len(mp.categories)}[kind]
		if n := count(q); n != want {
			t.Fatalf("%s nodes in the public scope = %d, want %d", kind, n, want)
		}
	}
	if count(`SELECT count(*) FROM app_config_definitions`) != 3 || count(`SELECT count(*) FROM app_config_allow_list`) != 4 {
		t.Fatal("want 3 definitions and 4 allow list items")
	}
	if n := count(`SELECT count(*) FROM resource_slot_types WHERE slot_name = 'mem' AND number_format_binary`); n != 1 {
		t.Fatalf("binary mem slot types = %d, want 1", n)
	}
	for _, kind := range []string{"app_config_definition", "app_config_allow_list"} {
		if n := count(`SELECT count(*) FROM virtual_entities WHERE entity_type = '` + kind + `'`); n != map[string]int{"app_config_definition": 3, "app_config_allow_list": 4}[kind] {
			t.Fatalf("%s nodes = %d", kind, n)
		}
	}
	if count(`SELECT count(*) FROM role_presets`) != presets || count(`SELECT count(*) FROM role_permission_presets`) != perms {
		t.Fatal("a second run changed the rows")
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
	seeds, err := readAppConfigSeeds("../../../seeds/manager")
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds.definitions) != 3 || len(seeds.allowList) != 4 {
		t.Fatalf("definitions = %d, allow list items = %d, want 3 and 4", len(seeds.definitions), len(seeds.allowList))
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
	seeds, err := readMetricPresetSeeds("../../../seeds/manager")
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds.categories) == 0 || len(seeds.presets) == 0 {
		t.Fatalf("categories = %d, presets = %d, want some of each", len(seeds.categories), len(seeds.presets))
	}
	const head = "kind: metric_preset\nversion: 1\nitems:\n  - id: ff5df9a1-e92d-4636-af73-eb491d5aeaca\n    name: a\n    metric_name: m\n"
	for name, body := range map[string]string{
		"unknown key":      head + "    query_template: m{${{labels}}}\n    rnak: 1\n",
		"bad template":     head + "    query_template: m{${{unknown}}}\n",
		"bad target type":  head + "    query_template: m{${{labels}}}\n    target_type: node\n",
		"bad id":           strings.Replace(head, "ff5df9a1-e92d-4636-af73-eb491d5aeaca", "x", 1) + "    query_template: m{${{labels}}}\n",
		"other kind":       strings.Replace(head, "kind: metric_preset", "kind: role_preset", 1) + "    query_template: m{${{labels}}}\n",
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
