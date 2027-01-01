package main

import (
	"slices"
	"strings"
	"testing"
)

// What a pull request runs in `test-short` for each kind of change.
func TestDecideShort(t *testing.T) {
	const handler = "internal/api/rest/agents"
	var pkgs []string
	for _, dir := range []string{
		handler, "internal/domain/entity", "internal/manager/app", "internal/worker/app", "tools/v1db", "internal/domain/permission",
		"internal/domain/recipe", "internal/store/api/a", sqlDir, migrateDir, templatedbDir, "tools/prtests",
	} {
		pkgs = append(pkgs, module+dir)
	}
	everyPackage := without(pkgs, sqlDir)
	tables := inputRuns(nil, nil)
	sqlInput := "internal/store/api/a/queries.sql"

	cases := []struct {
		name    string
		changes []change
		// every runs every package; otherwise the packages of added run beside the tables.
		every bool
		added []string
		// reason is a reason the plan has to give.
		reason string
	}{
		{name: "no change"},
		{name: "handler", changes: []change{{"M", handler + "/a.go"}}, added: []string{handler}},
		{name: "test file of a slow package", changes: []change{{"M", "tools/v1db/a_test.go"}}, added: []string{"tools/v1db"}},
		// The test of internal/domain/permission reads the entity kinds and is in the tables.
		{
			name:    "entity kind",
			changes: []change{{"M", "internal/domain/entity/a.go"}},
			added:   []string{"internal/domain/entity", "internal/domain/permission"},
		},
		{name: "testdata", changes: []change{{"M", handler + "/testdata/a.md"}}, added: []string{handler}},
		{name: "document", changes: []change{{"M", handler + "/AGENTS.md"}, {"M", ".github/AGENTS.md"}, {"M", "tools/prtests/a.md"}}},
		{name: "deleted package", changes: []change{{deleted, "internal/gone/a.go"}}},
		{
			name:    "renamed package",
			changes: []change{{deleted, "internal/gone/a.go"}, {added, handler + "/a.go"}},
			added:   []string{handler},
		},
		{name: "queries, without the SQL package", changes: []change{{"M", sqlInput}}, added: []string{"internal/store/api/a"}},
		{
			name:    "SQL package",
			changes: []change{{"M", sqlDir + "/sql_test.go"}},
			reason:  "sql-check runs " + sqlDir + ": " + sqlDir + "/sql_test.go is changed",
		},
		{
			name:    "new migration",
			changes: []change{{added, "migrations/0003_new.sql"}},
			added:   []string{migrateDir, templatedbDir},
		},
		{name: "changed migration", changes: []change{{"M", "migrations/0002_old.sql"}}, every: true},
		{name: "go.mod", changes: []change{{"M", "go.mod"}}, every: true},
		{name: "go.sum", changes: []change{{"M", "go.sum"}}, every: true},
		{name: "workflow", changes: []change{{"M", ".github/workflows/ci.yml"}}, every: true},
		{name: "action", changes: []change{{"M", ".github/actions/go-setup/action.yml"}}, every: true},
		{name: "CI script", changes: []change{{"M", ".github/scripts/a.sh"}}, every: true},
		{name: "prtests", changes: []change{{"M", "tools/prtests/plan.go"}}, every: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := decideShort(pkgs, tc.changes)
			if tc.reason != "" && !slices.Contains(p.reasons, tc.reason) {
				t.Errorf("reasons = %q, want %q", p.reasons, tc.reason)
			}
			if tc.every {
				if len(p.runs) != 1 || !slices.Equal(p.runs[0], everyPackage) {
					t.Fatalf("runs = %q, want every package but %s", p.runs, sqlDir)
				}
				return
			}
			if len(p.runs) != 2 {
				t.Fatalf("runs = %q, want the whole packages and the named tests", p.runs)
			}
			if slices.Contains(p.runs[0], module+sqlDir) {
				t.Errorf("%s runs", sqlDir)
			}
			for _, dir := range tc.added {
				if !slices.Contains(p.runs[0], module+dir) {
					t.Errorf("%s does not run: %q", dir, p.runs[0])
				}
			}
			// Nothing but the added packages and those of the tables.
			for _, pkg := range p.runs[0] {
				dir := strings.TrimPrefix(pkg, module)
				expected := slices.Contains(tc.added, dir)
				for _, in := range pathInputs() {
					expected = expected || slices.Contains(in.dirs, dir)
				}
				if !expected && !slices.Contains(tables[0], pkg) {
					t.Errorf("%s runs", dir)
				}
			}
			if !slices.Equal(p.runs[1], tables[1]) {
				t.Errorf("named tests = %q, want %q", p.runs[1], tables[1])
			}
		})
	}
}

// A commit that cannot be compared runs every package, and a module without a package is an error.
func TestRunShortWithoutABase(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module "+strings.TrimSuffix(module, "/")+"\n\ngo 1.27\n")
	var runs, reasons strings.Builder
	out := output{runs: &runs, reasons: &reasons}
	if err := run(t.Context(), root, []string{"short", "HEAD"}, out); err == nil || runs.Len() != 0 {
		t.Errorf("no package: error = %v, runs = %q", err, runs.String())
	}
	write(t, root, "a/a.go", "package a\n")
	write(t, root, sqlDir+"/a.go", "package sql\n")
	if err := run(t.Context(), root, []string{"short", "HEAD"}, out); err != nil {
		t.Fatal(err)
	}
	if want := module + "a\n"; runs.String() != want || !strings.Contains(reasons.String(), "cannot be compared") {
		t.Errorf("runs = %q, want %q; reasons:\n%s", runs.String(), want, reasons.String())
	}
}
