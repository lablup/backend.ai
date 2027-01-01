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
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// The runtime variant seed files of the repository pass the checks of a create and of the model
// definition, and a key the file format does not have, a definition a deployment cannot read and
// a UI option of another shape are errors.
func TestRuntimeVariantSeedFilesOfTheRepositoryAreValid(t *testing.T) {
	t.Parallel()
	seeds, err := readRuntimeVariantSeeds("../../../seeds/manager")
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds.variants) != 8 || len(seeds.presets) != 57 {
		t.Fatalf("variants = %d, presets = %d, want 8 and 57", len(seeds.variants), len(seeds.presets))
	}
	const variant = "kind: runtime_variant\nversion: 1\nitems:\n  - id: 9f6ef04f-2f8a-4ca8-a1b3-95911f407f92\n    name: a\n"
	const preset = "kind: runtime_variant_preset\nversion: 1\nitems:\n  - id: 77309dff-3a8f-4a63-ae1d-048aba37c883\n" +
		"    runtime_variant_id: 9f6ef04f-2f8a-4ca8-a1b3-95911f407f92\n    name: a\n    preset_target: args\n    value_type: str\n    key: -a\n"
	for name, tt := range map[string]struct{ kind, body string }{
		"unknown key":        {runtimeVariantSeedKind, variant + "    default_model_definition: {}\n    rnak: 1\n"},
		"no definition":      {runtimeVariantSeedKind, variant},
		"a list":             {runtimeVariantSeedKind, variant + "    default_model_definition: []\n"},
		"a port of text":     {runtimeVariantSeedKind, variant + "    default_model_definition: {models: [{service: {port: x}}]}\n"},
		"a bad health check": {runtimeVariantSeedKind, variant + "    default_model_definition: {models: [{service: {health_check: {enable: yes please}}}]}\n"},
		"preset key":         {runtimeVariantPresetSeedKind, preset + "    rnak: 1\n"},
		"preset option":      {runtimeVariantPresetSeedKind, preset + "    ui_option: {ui_type: slider}\n"},
	} {
		dir := t.TempDir()
		writeSeedFile(t, dir, tt.kind, tt.body)
		if _, err := readRuntimeVariantSeeds(dir); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// `manager seed apply` makes the runtime variants and presets of the repository, a user who is
// not an administrator reads them in the public scope, and a second run changes nothing, with the
// values an operator changed.
func TestSeedCommandAppliesTheRuntimeVariants(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	seeds, err := readRuntimeVariantSeeds("../../../seeds/manager")
	if err != nil {
		t.Fatal(err)
	}
	// apply runs the command and returns its exit code and what it printed, errors included.
	apply := func(dir string) (int, string) {
		var out bytes.Buffer
		code := runSeed(t.Context(), []string{"apply", dir, "-postgres-url", dbtest.URL(t, pool)}, seedProcess{getenv: noEnv, stdout: &out, stderr: &out})
		return code, out.String()
	}
	scan := func(q string) string {
		var v string
		if err := pool.QueryRow(t.Context(), q).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	rows := func() string {
		return scan(`SELECT (SELECT string_agg(v::text, ',' ORDER BY id) FROM runtime_variants v) ||
			(SELECT string_agg(p::text, ',' ORDER BY id) FROM runtime_variant_presets p)`)
	}

	// A preset of a variant that neither the files nor the database have writes nothing.
	orphan := t.TempDir()
	copyRolePresetSeeds(t, orphan)
	writeSeedFile(t, orphan, runtimeVariantPresetSeedKind, "kind: runtime_variant_preset\nversion: 1\nitems:\n  - id: "+
		uuid.Must(uuid.NewV7()).String()+"\n    runtime_variant_id: "+uuid.Must(uuid.NewV7()).String()+
		"\n    name: a\n    preset_target: args\n    value_type: str\n    key: -a\n")
	if code, out := apply(orphan); code != 1 || !strings.Contains(out, "has the runtime variant") {
		t.Fatalf("orphan preset = %d: %s", code, out)
	}
	if n := scan(`SELECT (SELECT count(*) FROM role_presets) + (SELECT count(*) FROM runtime_variant_presets)`); n != "0" {
		t.Fatalf("rows after the orphan preset = %s, want 0", n)
	}

	// An operator made a variant of a seed name before the seed ran.
	vllm := seeds.variants[0]
	other := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(t.Context(), `INSERT INTO runtime_variants (id, name, description, default_model_definition)
		VALUES ($1, $2, 'mine', '{}')`, other, vllm.Name); err != nil {
		t.Fatal(err)
	}
	if code, out := apply("../../../seeds/manager"); code != 0 || !strings.Contains(out, "runtime_variant vllm: unchanged (id "+other.String()+")") {
		t.Fatalf("first run = %d: %q", code, out)
	}
	if got := scan(`SELECT description || default_model_definition::text FROM runtime_variants WHERE name = 'vllm'`); got != "mine{}" {
		t.Fatalf("the variant of the operator = %q", got)
	}
	if n := scan(`SELECT count(*) FROM runtime_variants WHERE id = '` + vllm.ID.UUID().String() + `'`); n != "0" {
		t.Fatalf("variants of the file id of vllm = %s, want 0", n)
	}
	sglang := scan(`SELECT id FROM runtime_variants WHERE name = 'sglang'`)
	for id, want := range map[string]string{other.String(): "30", sglang: "27"} {
		if n := scan(`SELECT count(*) FROM runtime_variant_presets WHERE runtime_variant_id = '` + id + `'`); n != want {
			t.Fatalf("presets of %s = %s, want %s", id, n, want)
		}
	}
	public := assertPublicReadsRuntimeVariants(t, pool)
	if public.variants != len(seeds.variants) || public.presets != len(seeds.presets) {
		t.Fatalf("public search = %+v, want %d variants and %d presets", public, len(seeds.variants), len(seeds.presets))
	}
	// The variants and presets the seed made have their node.
	if n := scan(`SELECT count(*)::text FROM virtual_entities WHERE entity_type = 'runtime_variant'`); n != "7" {
		t.Fatalf("runtime variant nodes = %s, want 7", n)
	}
	if n := scan(`SELECT count(*)::text FROM virtual_entities WHERE entity_type = 'runtime_variant_preset'`); n != "57" {
		t.Fatalf("runtime variant preset nodes = %s, want 57", n)
	}
	// Each of them is owned and governed by the public scope.
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]int{"runtime_variant": 7, "runtime_variant_preset": 57} {
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities n
			JOIN entity_memberships m ON m.member_entity_id = n.id
			JOIN scope_bindings b ON b.virtual_entity_id = n.id AND b.scope_entity_id = m.virtual_entity_id
			JOIN virtual_entities s ON s.id = m.virtual_entity_id
			WHERE n.entity_type = $1 AND s.entity_type = $2 AND s.entity_id = $3`,
			kind, string(singletons.Public.Type), singletons.Public.UUID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Fatalf("%s rows of the public scope = %d, want %d", kind, n, want)
		}
	}

	// An operator changes a variant name and a preset value; a second run keeps them.
	for _, q := range []string{
		`UPDATE runtime_variants SET name = 'my-nim', updated_at = now() WHERE name = 'nim'`,
		`UPDATE runtime_variant_presets SET default_value = 'float', updated_at = now() WHERE key = '--dtype'`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	before := rows()
	code, out := apply("../../../seeds/manager")
	if code != 0 || strings.Contains(out, "runtime_variant nim: created") {
		t.Fatalf("second run = %d: %q", code, out)
	}
	if after := rows(); after != before {
		t.Fatal("a second run changed the runtime variants or the presets")
	}
}

// The rows the seed makes hold the values of the files. No file of the repository sets every
// field of a preset, so the files are the test's own.
func TestSeedCommandWritesTheValuesOfTheRuntimeVariantFiles(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	dir := t.TempDir()
	copyRolePresetSeeds(t, dir)
	writeSeedFile(t, dir, runtimeVariantSeedKind, `kind: runtime_variant
version: 1
items:
- id: 9f6ef04f-2f8a-4ca8-a1b3-95911f407f92
  name: a-variant
  description: A variant
  reads_vfolder_config_files: true
  default_model_definition:
    models:
    - name: a-model
      service:
        port: 8000
        health_check: {enable: true, path: /health, interval: 10.0, max_retries: 3}
`)
	writeSeedFile(t, dir, runtimeVariantPresetSeedKind, `kind: runtime_variant_preset
version: 1
items:
- id: 77309dff-3a8f-4a63-ae1d-048aba37c883
  runtime_variant_id: 9f6ef04f-2f8a-4ca8-a1b3-95911f407f92
  name: a-preset
  description: A preset
  rank: 700
  preset_target: env
  value_type: int
  default_value: "8"
  key: A_KEY
  required: true
  added_version: "1.2.0"
  deprecated_version: "2.3.4"
  category: a_category
  display_name: A Preset
  ui_option:
    ui_type: number_input
    number: {min: 1, max: 16}
`)
	var out bytes.Buffer
	args := []string{"apply", dir, "-postgres-url", dbtest.URL(t, pool)}
	if code := runSeed(t.Context(), args, seedProcess{getenv: noEnv, stdout: &out, stderr: &out}); code != 0 {
		t.Fatalf("seed = %d: %s", code, out.String())
	}
	for _, tt := range []struct{ query, want string }{
		{`SELECT to_jsonb(v) - '{created_at,updated_at}'::text[] AS got FROM runtime_variants v`, `{
			"id": "9f6ef04f-2f8a-4ca8-a1b3-95911f407f92", "name": "a-variant", "description": "A variant",
			"reads_vfolder_config_files": true, "metrics_port": null, "metrics_path": null,
			"default_model_definition": {"models": [{"name": "a-model", "service": {"port": 8000,
				"health_check": {"enable": true, "path": "/health", "interval": 10, "max_retries": 3}}}]}}`},
		{`SELECT to_jsonb(p) - '{created_at,updated_at,added_version_major,added_version_minor,added_version_patch,deprecated_version_major,deprecated_version_minor,deprecated_version_patch}'::text[] AS got FROM runtime_variant_presets p`, `{
			"id": "77309dff-3a8f-4a63-ae1d-048aba37c883", "runtime_variant_id": "9f6ef04f-2f8a-4ca8-a1b3-95911f407f92",
			"name": "a-preset", "description": "A preset", "rank": 700, "preset_target": "env", "value_type": "int",
			"default_value": "8", "key": "A_KEY", "required": true, "added_version": "1.2.0", "deprecated_version": "2.3.4",
			"category": "a_category", "display_name": "A Preset",
			"ui_option": {"ui_type": "number_input", "number": {"min": 1, "max": 16}}}`},
	} {
		var same bool
		var got string
		if err := pool.QueryRow(t.Context(), `SELECT got = $1::jsonb, got::text FROM (`+tt.query+`) AS r`, tt.want).Scan(&same, &got); err != nil {
			t.Fatal(err)
		}
		if !same {
			t.Errorf("row = %s, want %s", got, tt.want)
		}
	}
}

// publicCounts is what a public search returns.
type publicCounts struct{ variants, presets int }

// assertPublicReadsRuntimeVariants searches the public scope as a user with the public_member
// role only.
func assertPublicReadsRuntimeVariants(t *testing.T, pool *pgxpool.Pool) publicCounts {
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
	stores, err := newSeedRuntimeVariantStores(ctx, db.NewPools(pool, nil, nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	actx := requestctx.WithRequestID(ctx, "request-1")
	actx = requestctx.WithClientIP(actx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: rbac.User}
	actx = requestctx.WithActor(actx, requestctx.UserActor(u, u))
	variants, err := stores.variants.PublicSearch(actx, runtimevariant.VariantSearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	presets, err := stores.presets.PublicSearch(actx, runtimevariant.PresetSearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	return publicCounts{variants: variants.Total, presets: presets.Total}
}

// writeSeedFile writes body as the file <dir>/<kind>/a.yaml.
func writeSeedFile(t *testing.T, dir, kind, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, kind), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, kind, "a.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
