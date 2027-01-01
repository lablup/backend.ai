package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	migrateTests = migrateDir + "/"
	newTest      = migrateTests + "new_test.go"
)

func testPackages() []string {
	var pkgs []string
	for _, dir := range []string{
		"internal/domain/entity", "internal/manager/app", sqlDir, migrateDir, "internal/worker/app", "tools/v1db",
		templatedbDir, "internal/store/api/a", "internal/store/api/b",
	} {
		pkgs = append(pkgs, module+dir)
	}
	return pkgs
}

// checkout writes the test files of the migrations and returns its root.
func checkout(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		migrateTests + "helper_test.go": `package migrate_test

import "testing"

type seed struct{}

func (seed) rows() {}

func open(t *testing.T) seed { return seed{} }

func TestUpAppliesAll(t *testing.T) { open(t) }

func TestMigration0001Helper(t *testing.T) { open(t) }
`,
		migrateTests + "old_test.go": `package migrate_test

import "testing"

func TestMigration0002Old(t *testing.T) { open(t).rows() }
`,
		newTest: `package migrate_test

import "testing"

const newStep = "new"

func TestMigration0003New(t *testing.T) { open(t) }
`,
		migrationTestDir + "/server_test.go": `//go:build integration

package migrationtest_test

import "testing"

func TestMigration0004Server(t *testing.T) {}
`,
		"internal/manager/app/app_test.go": `package app

import "testing"

func TestMain(m *testing.M) {}
`,
		"internal/manager/app/export_test.go": `package app

const Exported = 1
`,
		"internal/manager/app/exported_test.go": `package app_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/manager/app"
)

func TestExported(t *testing.T) { _ = app.Exported }
`,
		"internal/manager/app/fake_test.go": `package app_test

type fake struct{}

func newFake() fake { return fake{} }

func (fake) body() {}
`,
		"internal/manager/app/server_test.go": `package app_test

func newServer() { newFake() }
`,
		"internal/manager/app/one_test.go": `package app_test

import "testing"

func TestOne(t *testing.T) { newServer() }
`,
		"internal/manager/app/two_test.go": `package app_test

import "testing"

type other struct{}

func (other) body() {}

func TestTwo(t *testing.T) { other{}.body() }
`,
		"internal/store/api/a/queries.sql":     "-- a\n",
		"internal/domain/entity/testdata/a.md": "a\n",
		"tools/v1db/schema/fresh.sql":          "-- fresh\n",
	}
	for name, src := range files {
		write(t, root, name, src)
	}
	return root
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	full := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// lines is the runs of a plan without the module path.
func lines(p plan) []string {
	var out []string
	for _, run := range p.runs {
		out = append(out, strings.ReplaceAll(strings.Join(run, " "), module, ""))
	}
	return out
}

func TestDecide(t *testing.T) {
	const (
		usual = "internal/domain/entity"
		app   = "internal/manager/app/"
		push  = "internal/domain/entity internal/manager/app " + migrateDir + " internal/worker/app tools/v1db " +
			templatedbDir + " internal/store/api/a internal/store/api/b"
		added003 = "migrations/0003_new.sql"
	)
	filtered := func(names, dir string) string { return "-run ^(" + names + ")$ " + dir }
	modified := func(files ...string) []change {
		var changes []change
		for _, file := range files {
			changes = append(changes, change{"M", file})
		}
		return changes
	}
	cases := []struct {
		name    string
		changes []change
		want    []string
	}{
		{"no change", nil, nil},
		{"workflow", modified(".github/workflows/ci.yml", ".github/AGENTS.md"), nil},
		{"document of a package", modified("internal/domain/entity/AGENTS.md", migrateDir+"/KNOWLEDGE.md"), nil},
		{"code of a package", modified("internal/domain/entity/a.go"), []string{usual}},
		{"testdata, a document included", modified("internal/domain/entity/testdata/a.md"), []string{usual}},
		{"queries", modified("internal/store/api/a/queries.sql"), []string{"internal/store/api/a"}},
		{"generated queries", modified("internal/store/api/a/internal/sqlgen/queries.sql.go"), []string{"internal/store/api/a"}},
		{"generated table hashes", modified("internal/store/api/b/uses_gen_test.go"), []string{"internal/store/api/b"}},
		{"deleted package", []change{{deleted, "internal/gone/a.go"}, {deleted, "internal/gone/queries.sql"}}, nil},
		{
			"deleted data directory of a package",
			[]change{{deleted, "internal/domain/entity/templates/a.tmpl"}},
			[]string{usual},
		},
		{
			"deleted data directory of a slow package",
			[]change{{deleted, "tools/v1db/removed/fresh.sql"}, {deleted, "tools/v1db/removed/upgraded.sql"}},
			[]string{"tools/v1db"},
		},
		{
			"deleted package below another",
			[]change{
				{deleted, "internal/domain/entity/gone/a.go"},
				{deleted, "internal/domain/entity/gone/queries.sql"},
				{deleted, "internal/domain/entity/gone/templates/a.tmpl"},
			},
			nil,
		},
		{
			"data kept by a deleted package",
			[]change{{deleted, "internal/domain/entity/gone/a.go"}, {"M", "internal/domain/entity/gone/a.yaml"}},
			[]string{usual},
		},
		{
			"new migration",
			[]change{{added, added003}, {added, newTest}},
			[]string{templatedbDir, filtered("TestMigration0003New|TestUpAppliesAll", migrateDir)},
		},
		{
			"new migration tested beside the server",
			[]change{{added, "migrations/0004_new.sql"}},
			[]string{templatedbDir, filtered("TestUpAppliesAll", migrateDir)},
		},
		{
			"changed test file of the migrations",
			modified(migrateTests + "old_test.go"),
			[]string{filtered("TestMigration0002Old|TestUpAppliesAll", migrateDir)},
		},
		{"changed helper other files use", modified(migrateTests + "helper_test.go"), []string{migrateDir}},
		{"changed migration", modified("migrations/0002_old.sql"), []string{push}},
		{"deleted migration", []change{{deleted, "migrations/0002_old.sql"}}, []string{push}},
		{
			"renamed migration",
			[]change{{deleted, "migrations/0002_old.sql"}, {added, "migrations/0003_old.sql"}},
			[]string{push},
		},
		{"deleted test file of the migrations", []change{{deleted, migrateTests + "gone_test.go"}}, []string{migrateDir}},
		{"code of the migrations", modified(migrateDir + "/migrate.go"), []string{migrateDir}},
		{"seed", modified("seeds/manager/role_preset/a.yaml"), []string{migrateDir}},
		{"upgrade guide", modified("migrations/docs/upgrade.md"), []string{migrateDir}},
		{"constants the tests read", modified("internal/domain/recipe/recipe.go"), []string{migrateDir}},
		{"code of a slow package", modified(app+"a.go", "internal/worker/app/a.go"), nil},
		{"test file of a slow package", modified(app + "two_test.go"), []string{filtered("TestTwo", "internal/manager/app")}},
		{
			"helper used through another helper",
			modified(app + "fake_test.go"),
			[]string{filtered("TestOne", "internal/manager/app")},
		},
		{
			"helper an external test package selects",
			modified(app + "export_test.go"),
			[]string{filtered("TestExported", "internal/manager/app")},
		},
		{"TestMain of a slow package", modified(app + "app_test.go"), []string{"internal/manager/app"}},
		{"deleted test file of a slow package", []change{{deleted, app + "gone_test.go"}}, []string{"internal/manager/app"}},
		{"data of a slow package", modified("tools/v1db/schema/fresh.sql"), []string{"tools/v1db"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := decide(t.Context(), checkout(t), testPackages(), tc.changes)
			if err != nil {
				t.Fatal(err)
			}
			if got := lines(p); !slices.Equal(got, tc.want) {
				t.Errorf("runs:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// TestDecideRunsEveryDatabaseTest lists the packages of a real module.
func TestDecideRunsEveryDatabaseTest(t *testing.T) {
	root := checkout(t)
	write(t, root, "go.mod", "module "+strings.TrimSuffix(module, "/")+"\n\ngo 1.27\n")
	dbTest := "package a_test\n\nimport _ \"" + module + testdbDir + "\"\n"
	write(t, root, testdbDir+"/testdb.go", "package testdb\n")
	pkgs := []string{module + testdbDir, module + migrateDir}
	for _, dir := range []string{"internal/store/api/a", "internal/worker/app", sqlDir, "internal/domain/entity"} {
		write(t, root, dir+"/a.go", "package a\n")
		if dir != "internal/domain/entity" {
			write(t, root, dir+"/db_test.go", dbTest)
		}
		pkgs = append(pkgs, module+dir)
	}
	const dbPackages = "internal/store/api/a"
	// The tests of the migrations run with their own inputs, which are fewer.
	withMigrate := migrateDir + " " + dbPackages
	for _, tc := range []struct{ file, want string }{
		{testdbDir + "/testdb.go", testdbDir + " " + withMigrate},
		{templatedbDir + "/templatedb.go", withMigrate},
		{"go.mod", withMigrate},
		{"go.sum", withMigrate},
		{"internal/dbtest/seed/minimum/a.yaml", dbPackages},
	} {
		t.Run(tc.file, func(t *testing.T) {
			p, err := decide(t.Context(), root, pkgs, []change{{"M", tc.file}})
			if err != nil {
				t.Fatal(err)
			}
			if got := lines(p); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("runs:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestDecideRefusesAMigrationWithoutATest(t *testing.T) {
	untested := change{added, "migrations/0009_untested.sql"}
	cases := []struct {
		name    string
		changes []change
	}{
		{"alone", []change{untested}},
		{"with code every test runs for", []change{untested, {"M", "go.mod"}}},
		{"with a changed migration", []change{{"M", "migrations/0002_old.sql"}, untested}},
		{"with a file that has no number", []change{untested, {added, "migrations/later.sql"}}},
		{"renumbered", []change{{deleted, "migrations/0002_old.sql"}, {added, "migrations/0009_old.sql"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decide(t.Context(), checkout(t), testPackages(), tc.changes)
			if err == nil || !strings.Contains(err.Error(), "migration 0009 has no test") {
				t.Errorf("error = %v, want one naming migration 0009", err)
			}
		})
	}
}

func git(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// TestRun compares a real merge commit, and a commit that is not one.
func TestRun(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(name, "test")
	}
	for _, name := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "test@example.com")
	}
	root := checkout(t)
	write(t, root, "go.mod", "module "+strings.TrimSuffix(module, "/")+"\n\ngo 1.27\n")
	write(t, root, "internal/domain/entity/a.go", "package entity\n")
	write(t, root, "internal/manager/app/a.go", "package app\n")
	write(t, root, templatedbDir+"/a.go", "package templatedb\n")
	write(t, root, migrateDir+"/migrate.go", "package migrate\n")
	commit := func(message string) {
		git(t, root, "add", "--all")
		git(t, root, "commit", "--quiet", "--message="+message)
	}
	git(t, root, "init", "--quiet", "--initial-branch=base")
	commit("base")
	git(t, root, "switch", "--quiet", "--create", "pr")
	write(t, root, "migrations/0003_new.sql", "-- new\n")
	commit("new migration")
	git(t, root, "switch", "--quiet", "--detach", "base")
	git(t, root, "merge", "--quiet", "--no-ff", "--message=merge", "pr")

	for _, tc := range []struct{ name, commit, want string }{
		{
			"merge commit", "HEAD",
			templatedbDir + "\n-run ^(TestMigration0003New|TestUpAppliesAll)$ " + migrateDir + "\n",
		},
		{
			"not a merge commit", "base",
			templatedbDir + " internal/domain/entity internal/manager/app " + migrateDir + "\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var runs, reasons strings.Builder
			out := output{runs: &runs, reasons: &reasons}
			if err := run(t.Context(), root, []string{tc.commit}, out); err != nil {
				t.Fatal(err)
			}
			if got := strings.ReplaceAll(runs.String(), module, ""); got != tc.want {
				t.Errorf("runs:\n%s\nwant:\n%s\nreasons:\n%s", got, tc.want, reasons.String())
			}
		})
	}
}
