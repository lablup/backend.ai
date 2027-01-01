package migrate_test

import (
	"database/sql"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const recipesStep = "recipes"

type recipeSeedFile struct {
	Items []struct {
		Permissions map[string][]string `yaml:"permissions"`
	} `yaml:"items"`
}

// The ids of the rows of recipeDB.
const (
	rcRecipe   = "0192a1b2-0000-7000-8000-000000000a01"
	rcOther    = "0192a1b2-0000-7000-8000-000000000a02"
	rcRevision = "0192a1b2-0000-7000-8000-000000000a03"
	rcForeign  = "0192a1b2-0000-7000-8000-000000000a04"
	rcConfig   = "0192a1b2-0000-7000-8000-000000000a05"
	rcModel    = "0192a1b2-0000-7000-8000-000000000a06"
	rcImage    = "0192a1b2-0000-7000-8000-000000000a07"
	rcVariant  = "0192a1b2-0000-7000-8000-000000000a08"
	rcPreset   = "0192a1b2-0000-7000-8000-000000000a09"
	rcVFolder  = "0192a1b2-0000-7000-8000-000000000a0a"
	rcProject  = "0192a1b2-0000-7000-8000-000000000a0b"
	rcUser     = "0192a1b2-0000-7000-8000-000000000a0c"
)

const insertRecipe = `INSERT INTO public.recipes (name, kind, scope_type, project_id, user_id, state, deleted_at)
	VALUES ($1, 'session', $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5::text, CASE WHEN $5::text = 'deleted' THEN now() END)`

// recipeDB is a database of one connection through the recipe tables, with a public recipe and
// a revision and a configuration of it, a second recipe with a revision, and a device model.
func recipeDB(t *testing.T) *sql.DB {
	t.Helper()
	db := openThrough(t, recipesStep)
	db.SetMaxOpenConns(1)
	mustExec(t, db, `INSERT INTO public.recipes (id, name, kind, scope_type) VALUES ($1, 'r1', 'session', 'public'), ($2, 'r2', 'session', 'public')`, rcRecipe, rcOther)
	mustExec(t, db, `INSERT INTO public.recipe_revisions (id, recipe_id, number) VALUES ($1, $2, 1), ($3, $4, 1)`, rcRevision, rcRecipe, rcForeign, rcOther)
	mustExec(t, db, `INSERT INTO public.recipe_configurations (id, revision_id, name, rank, device_condition) VALUES ($1, $2, 'c1', 1, 'named')`, rcConfig, rcRevision)
	mustExec(t, db, `INSERT INTO public.device_models (id, vendor, display_name, memory) VALUES ($1, 'NVIDIA', 'H100', 80)`, rcModel)
	return db
}

// withoutForeignKeys runs the statements with the foreign keys off.
func withoutForeignKeys(t *testing.T, db *sql.DB, queries ...string) {
	t.Helper()
	mustExec(t, db, `SET session_replication_role = replica`)
	for _, query := range queries {
		mustExec(t, db, query)
	}
	mustExec(t, db, `SET session_replication_role = origin`)
}

func TestMigration0101ARecipeNameIsUniqueInItsScope(t *testing.T) {
	t.Parallel()
	db := openThrough(t, recipesStep)
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	for _, c := range []struct {
		scope, project, user, constraint string
	}{
		{"public", "", "", "uq_recipes_public_name"},
		{"project", rcProject, "", "uq_recipes_project_name"},
		{"user", "", rcUser, "uq_recipes_user_name"},
	} {
		mustExec(t, db, insertRecipe, "n", c.scope, c.project, c.user, "deleted")
		mustExec(t, db, insertRecipe, "n", c.scope, c.project, c.user, "ready")
		wantRefused(t, execError(t, db, insertRecipe, "n", c.scope, c.project, c.user, "ready"), c.constraint)
	}
	wantRefused(t, execError(t, db, insertRecipe, "m", "public", rcProject, "", "ready"), "ck_recipes_project_id")
	wantRefused(t, execError(t, db, insertRecipe, "m", "user", "", "", "ready"), "ck_recipes_user_id")
}

func TestMigration0101ADeviceIsSupportedOnceAndACurrentRevisionIsOfItsRecipe(t *testing.T) {
	t.Parallel()
	db := recipeDB(t)
	const insert = `INSERT INTO public.recipe_device_supports (revision_id, configuration_id, device_model_id, status, reason)
		VALUES ($1, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, NULLIF($5, ''))`
	for _, model := range []string{rcModel, ""} {
		mustExec(t, db, insert, rcRevision, rcConfig, model, "unverified", "")
		wantRefused(t, execError(t, db, insert, rcRevision, rcConfig, model, "unverified", ""), "uq_recipe_device_supports_configuration_device")
	}
	mustExec(t, db, insert, rcRevision, "", rcModel, "unsupported", "too little memory")
	wantRefused(t, execError(t, db, insert, rcRevision, "", rcModel, "unsupported", "again"), "uq_recipe_device_supports_unsupported_device")
	wantRefused(t, execError(t, db, insert, rcRevision, "", rcModel, "unsupported", ""), "ck_recipe_device_supports_unsupported_device")

	const current = `UPDATE public.recipes SET current_revision_id = $1 WHERE id = $2`
	mustExec(t, db, current, rcRevision, rcRecipe)
	wantRefused(t, execError(t, db, current, rcForeign, rcRecipe), "fk_recipes_current_revision_id_recipe_revisions")
}

func TestMigration0101ADeletedEntityLeavesTheReferenceOfARecipe(t *testing.T) {
	t.Parallel()
	db := recipeDB(t)
	withoutForeignKeys(t, db,
		`INSERT INTO public.images (id, name, image, registry, namespace_id, architecture, config_digest, size_bytes, type, labels)
			VALUES ('`+rcImage+`', 'i', 'i', 'r', '`+rcProject+`', 'x86_64', 'sha256:0', 1, 'COMPUTE', '{}')`,
		`INSERT INTO public.runtime_variants (id, name, default_model_definition) VALUES ('`+rcVariant+`', 'v', '{}')`,
		`INSERT INTO public.runtime_variant_presets (id, runtime_variant_id, name, rank, preset_target, value_type, key)
			VALUES ('`+rcPreset+`', '`+rcVariant+`', 'p', 100, 'env', 'str', 'K')`,
		`INSERT INTO public.vfolders (id, project_id, name, quota_scope_id, storage_volume_id, state, usage_mode, default_mount_permission, cloneable)
			VALUES ('`+rcVFolder+`', '`+rcProject+`', 'f', 'project:0192a1b2-0100-7000-8000-000000000023', '`+rcProject+`', 'ready', 'general', 'rw', false)`)
	mustExec(t, db, `INSERT INTO public.recipe_references (revision_id, location, kind, image_id, runtime_variant_id, runtime_variant_preset_id, vfolder_id) VALUES
		($1, 'image', 'image', $2, NULL, NULL, NULL), ($1, 'variant', 'runtime_variant', NULL, $3, NULL, NULL),
		($1, 'preset', 'runtime_variant_preset', NULL, NULL, $4, NULL), ($1, 'input', 'vfolder', NULL, NULL, NULL, $5)`,
		rcRevision, rcImage, rcVariant, rcPreset, rcVFolder)
	wantRefused(t, execError(t, db, `INSERT INTO public.recipe_references (revision_id, location, kind, image_id) VALUES ($1, 'x', 'runtime_variant', $2)`,
		rcRevision, rcImage), "ck_recipe_references_target")
	mustExec(t, db, `INSERT INTO public.recipe_device_supports (revision_id, configuration_id, device_model_id) VALUES ($1, $2, $3)`,
		rcRevision, rcConfig, rcModel)

	for _, c := range []struct{ table, id string }{
		{"images", rcImage}, {"runtime_variant_presets", rcPreset}, {"runtime_variants", rcVariant},
		{"vfolders", rcVFolder}, {"device_models", rcModel},
	} {
		if err := deleteRow(t, db, c.table, c.id); err != nil {
			t.Fatalf("delete from %s: %v", c.table, err)
		}
	}
	wantText(t, db, "image,runtime_variant,runtime_variant_preset,vfolder", `SELECT string_agg(kind, ',' ORDER BY kind)
		FROM public.recipe_references WHERE num_nonnulls(image_id, runtime_variant_id, runtime_variant_preset_id, vfolder_id) = 0`)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.recipe_device_supports`)
}

// The values a CHECK of the recipe tables lists are the constants of their type in the domain,
// so a value added on one side only fails. The schema is that of the last step that writes one of
// those checks.
func TestMigration0151TheRecipeChecksHoldTheValuesOfTheDomain(t *testing.T) {
	t.Parallel()
	db := openThrough(t, recipeFrontendsStep)
	constants := domainConstants(t, "../../../domain/recipe")
	quoted := regexp.MustCompile(`'([^']*)'`)
	for constraint, typ := range map[string]string{
		"ck_recipes_kind":                           "Kind",
		"ck_recipes_scope_type":                     "ScopeType",
		"ck_recipe_configurations_device_condition": "ConditionType",
		"ck_recipe_device_supports_status":          "SupportStatus",
		"ck_recipe_references_kind":                 "ReferenceKind",
	} {
		var definition string
		if err := db.QueryRow(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = $1`, constraint).Scan(&definition); err != nil {
			t.Fatal(err)
		}
		var values []string
		for _, m := range quoted.FindAllStringSubmatch(definition, -1) {
			values = append(values, m[1])
		}
		slices.Sort(values)
		if want := slices.Sorted(slices.Values(constants[typ])); !slices.Equal(values, want) {
			t.Errorf("%s holds %v, the domain constants of %s are %v", constraint, values, typ, want)
		}
	}
}

// domainConstants are the string constants declared with a type in the Go files of dir, by the
// name of the type.
func domainConstants(t *testing.T, dir string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			typ, ok := spec.Type.(*ast.Ident)
			if !ok {
				return true
			}
			for _, v := range spec.Values {
				if lit, ok := v.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					value, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					out[typ.Name] = append(out[typ.Name], value)
				}
			}
			return true
		})
	}
	return out
}

// The presets of an existing installation and their roles get the bits of `recipe` that the
// seed files give a new installation.
func TestMigration0101RecipePermissionsAreThoseOfTheSeedFiles(t *testing.T) {
	t.Parallel()
	db := openBefore(t, recipesStep)
	bit := map[string]string{"read": "1", "update": "2", "create": "4", "soft_delete": "8", "hard_delete": "16"}
	var want []string
	for _, p := range []struct{ file, name, scope string }{
		{"domain-admin", "domain_admin", "domain"}, {"domain-member", "domain_member", "domain"},
		{"project-admin", "project_admin", "project"}, {"project-member", "project_member", "project"},
		{"public-member", "public_member", "global"}, {"user-owner", "user_owner", "user"},
	} {
		preset := queryID(t, db, `INSERT INTO public.role_presets (name, scope_type, scope_id, updated_at)
			VALUES ($1, $2::text, (SELECT id FROM public.global_entities WHERE name = 'public' AND $2::text = 'global'), now()) RETURNING id`, p.name, p.scope)
		mustExec(t, db, `INSERT INTO public.roles (name, source, scope_type, scope_id, role_preset_id, updated_at)
			SELECT $1, 'system', 'global', id, $2, now() FROM public.global_entities WHERE name = 'public'`, p.name, preset)

		data, err := os.ReadFile("../../../../seeds/manager/role_preset/" + p.file + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		var file recipeSeedFile
		if err := yaml.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		if len(file.Items) != 1 {
			t.Fatalf("%s has %d items", p.file, len(file.Items))
		}
		for _, operation := range file.Items[0].Permissions["recipe"] {
			want = append(want, p.name+":"+bit[operation])
		}
	}
	slices.Sort(want)

	mustUpThrough(t, db, recipesStep)

	for _, query := range []string{
		`SELECT p.name, x.permission FROM public.role_permission_presets x JOIN public.role_presets p ON p.id = x.role_preset_id WHERE x.entity_type = 'recipe'`,
		`SELECT r.name, x.permission FROM public.permissions x JOIN public.roles r ON r.id = x.role_id WHERE x.entity_type = 'recipe'`,
	} {
		wantText(t, db, strings.Join(want, ","),
			`SELECT string_agg(name || ':' || permission, ',' ORDER BY (name || ':' || permission) COLLATE "C") FROM (`+query+`) AS y`)
	}
}
