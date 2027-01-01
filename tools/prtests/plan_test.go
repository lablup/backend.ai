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
		all   = "internal/domain/entity " + migrateDir
		push  = "internal/domain/entity internal/manager/app " + migrateDir + " internal/worker/app tools/v1db"
	)
	filtered := func(names string) []string {
		return []string{usual, "-run ^(" + names + ")$ " + migrateDir}
	}
	cases := []struct {
		name    string
		changes []change
		want    []string
	}{
		{"no migration", []change{{"M", "internal/domain/entity/a.go"}, {"M", migrateDir + "/KNOWLEDGE.md"}}, []string{usual}},
		{"no change", nil, []string{usual}},
		{
			"new migration",
			[]change{{added, "migrations/0003_new.sql"}, {added, newTest}},
			filtered("TestMigration0003New|TestUpAppliesAll"),
		},
		{
			"new migration tested beside the server",
			[]change{{added, "migrations/0004_new.sql"}},
			filtered("TestUpAppliesAll"),
		},
		{
			"changed test file",
			[]change{{"M", migrateTests + "old_test.go"}},
			filtered("TestMigration0002Old|TestUpAppliesAll"),
		},
		{"changed helper other files use", []change{{"M", migrateTests + "helper_test.go"}}, []string{all}},
		{"changed migration", []change{{"M", "migrations/0002_old.sql"}}, []string{push}},
		{"deleted migration", []change{{deleted, "migrations/0002_old.sql"}}, []string{push}},
		{
			"renamed migration",
			[]change{{deleted, "migrations/0002_old.sql"}, {added, "migrations/0003_old.sql"}},
			[]string{push},
		},
		{"deleted test file", []change{{deleted, migrateTests + "gone_test.go"}}, []string{all}},
		{"code of the migrations", []change{{"M", migrateDir + "/migrate.go"}}, []string{all}},
		{"test database code", []change{{"M", "internal/dbtest/templatedb/templatedb.go"}}, []string{all}},
		{"seed", []change{{"M", "seeds/manager/role_preset/a.yaml"}}, []string{all}},
		{"module", []change{{"M", "go.mod"}}, []string{all}},
		{"upgrade guide", []change{{"M", "migrations/docs/upgrade.md"}}, []string{all}},
		{"constants the tests read", []change{{"M", "internal/domain/recipe/recipe.go"}}, []string{all}},
		{
			"test file of a slow package",
			[]change{{"M", "internal/manager/app/a_test.go"}, {"M", "internal/worker/app/a.go"}},
			[]string{"internal/domain/entity internal/manager/app"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := decide(checkout(t), testPackages(), tc.changes)
			if err != nil {
				t.Fatal(err)
			}
			if got := lines(p); !slices.Equal(got, tc.want) {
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
			_, err := decide(checkout(t), testPackages(), tc.changes)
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
			"internal/domain/entity\n-run ^(TestMigration0003New|TestUpAppliesAll)$ " + migrateDir + "\n",
		},
		{
			"not a merge commit", "base",
			"internal/domain/entity internal/manager/app " + migrateDir + "\n",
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
