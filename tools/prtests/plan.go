package main

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	// sqlDir is the package `sql-check` runs.
	sqlDir = "internal/store/common/sql"
	// migrateDir holds the tests of the migrations.
	migrateDir = "internal/store/common/migrate"
	// migrationTestDir holds the tests of the migrations that need the server or a store.
	migrationTestDir = "internal/dbtest/migrationtest"
	migrationsDir    = "migrations"
	// dbtestDir holds the code the database tests run with.
	dbtestDir = "internal/dbtest"
	// testdbDir is the package every database test depends on.
	testdbDir = "internal/dbtest/testdb"
	// templatedbDir holds the tests of the template database the migrations build.
	templatedbDir = "internal/dbtest/templatedb"
)

// slowDirs is the packages of which a pull request runs only the tests its test files ask for.
func slowDirs() []string {
	return []string{"internal/worker/app", "internal/manager/app", "tools/v1db"}
}

// plan is the runs of `go test` of a pull request, each as its arguments, and why.
type plan struct {
	runs    [][]string
	reasons []string
}

// everything is the run of a push.
func everything(pkgs []string, reason string) plan {
	return plan{
		runs:    [][]string{without(pkgs, sqlDir)},
		reasons: []string{"every package a push runs: " + reason},
	}
}

func without(pkgs []string, dirs ...string) []string {
	return slices.DeleteFunc(slices.Clone(pkgs), func(pkg string) bool {
		return slices.Contains(dirs, strings.TrimPrefix(pkg, module))
	})
}

// isMigration reports whether file is a migration file.
func isMigration(file string) bool {
	return path.Dir(file) == migrationsDir && strings.HasSuffix(file, ".sql")
}

// aroundTheTests reports whether file is code or data the tests of the migrations run with,
// whichever migration they check.
func aroundTheTests(file string) bool {
	// The tests run the queries of the upgrade guide.
	if file == migrationsDir+"/docs/upgrade.md" {
		return true
	}
	if strings.HasSuffix(file, ".md") {
		return false
	}
	if file == "go.mod" || file == "go.sum" {
		return true
	}
	// Seeds the tests compare the rows of the migrations with.
	if strings.HasPrefix(file, "seeds/manager/") || strings.HasPrefix(file, "internal/service/metricpreset/testdata/") {
		return true
	}
	if strings.HasPrefix(file, migrateDir+"/") {
		return !strings.HasSuffix(file, "_test.go")
	}
	dirs := []string{
		// The tests read the constants of the recipes from their source.
		"internal/domain/recipe",
		migrationsDir, "internal/dbtest", migrationTestDir, "internal/dbtest/templatedb",
		"internal/dbtest/testdb", "internal/dbtest/ruletest", "internal/dbtest/presettest",
	}
	return strings.HasSuffix(file, ".go") && !strings.HasSuffix(file, "_test.go") && slices.Contains(dirs, path.Dir(file))
}

// migrateChanges is what a pull request changes for the tests of migrateDir.
type migrateChanges struct {
	// all is why every test runs, or empty.
	all string
	// numbers is the numbers of the new migrations.
	numbers []string
	// testFiles is the added and changed test files.
	testFiles []string
}

// sortChanges sorts the changes. rewritten is a migration that is not a new one: changed, deleted
// or under a name without a number. The numbers of the new ones are collected either way.
func sortChanges(changes []change) (sorted migrateChanges, rewritten string) {
	number := regexp.MustCompile(`^(\d{4})_[^/]*\.sql$`)
	for _, c := range changes {
		testFile := path.Dir(c.path) == migrateDir && strings.HasSuffix(c.path, "_test.go")
		switch {
		case isMigration(c.path):
			m := number.FindStringSubmatch(path.Base(c.path))
			if c.status != added || m == nil {
				rewritten = c.path
				continue
			}
			sorted.numbers = append(sorted.numbers, m[1])
		case testFile && c.status == deleted:
			sorted.all = "a test file is deleted: " + c.path
		case testFile:
			sorted.testFiles = append(sorted.testFiles, c.path)
		case aroundTheTests(c.path):
			sorted.all = "the tests depend on " + c.path
		}
	}
	return sorted, rewritten
}

// packageDir returns the directory of the package a change counts as, or "". dirs is the
// packages of the module and deletedCode the directories with a deleted .go file: such a
// directory that is no package any more was a package, and a file deleted with it does not count
// as one of the package above. A file that stays, or of a directory that held only data, does.
func packageDir(dirs, deletedCode map[string]bool, c change) string {
	file := c.path
	dir := path.Dir(file)
	if before, _, ok := strings.Cut(file, "/testdata/"); ok {
		dir = before
	} else if strings.HasSuffix(file, ".md") {
		return ""
	}
	// The queries sqlc generates belong to the store that holds queries.sql.
	dir = strings.TrimSuffix(dir, "/internal/sqlgen")
	for !dirs[dir] {
		// A .go file outside every package is of a deleted one, or of one no build holds.
		if dir == "." || strings.HasSuffix(file, ".go") || c.status == deleted && deletedCode[dir] {
			return ""
		}
		dir = path.Dir(dir)
	}
	return dir
}

// usedByDBTests returns a change of what every database test runs with, or "".
func usedByDBTests(changes []change) string {
	for _, c := range changes {
		if c.path == "go.mod" || c.path == "go.sum" {
			return c.path
		}
		if strings.HasPrefix(c.path, dbtestDir+"/") && !strings.HasSuffix(c.path, "_test.go") &&
			!strings.HasSuffix(c.path, ".md") {
			return c.path
		}
	}
	return ""
}

// packageDirs returns what packageDir gives each change, in the order of the changes.
func packageDirs(pkgs []string, changes []change) []string {
	dirs := map[string]bool{}
	for _, pkg := range pkgs {
		dirs[strings.TrimPrefix(pkg, module)] = true
	}
	deletedCode := map[string]bool{}
	for _, c := range changes {
		if c.status == deleted && strings.HasSuffix(c.path, ".go") {
			deletedCode[path.Dir(c.path)] = true
		}
	}
	out := make([]string, len(changes))
	for i, c := range changes {
		out[i] = packageDir(dirs, deletedCode, c)
	}
	return out
}

// decide returns the runs for the changes of a pull request; root is its checkout.
func decide(ctx context.Context, root string, pkgs []string, changes []change) (plan, error) {
	sorted, rewritten := sortChanges(changes)
	// A new migration needs its test whatever runs.
	selected, err := selectTests(root, sorted)
	if err != nil {
		return plan{}, err
	}
	if rewritten != "" {
		return everything(pkgs, "a merged migration is changed: "+rewritten), nil
	}

	var p plan
	chosen := map[string]bool{}
	slowChanges := map[string][]change{}
	dirs := packageDirs(pkgs, changes)
	for i, c := range changes {
		dir := dirs[i]
		switch {
		case dir == "" || dir == sqlDir || dir == migrateDir:
		case slices.Contains(slowDirs(), dir):
			slowChanges[dir] = append(slowChanges[dir], c)
		case !chosen[dir]:
			chosen[dir] = true
			p.reasons = append(p.reasons, "runs "+dir+": "+c.path+" is changed")
		}
	}
	if len(sorted.numbers) > 0 {
		chosen[templatedbDir] = true
		p.reasons = append(p.reasons, "runs "+templatedbDir+": a migration is added")
	}
	if file := usedByDBTests(changes); file != "" {
		dbPkgs, err := listDBPackages(ctx, root)
		if err != nil {
			return plan{}, err
		}
		for _, pkg := range dbPkgs {
			dir := strings.TrimPrefix(pkg, module)
			if dir != sqlDir && dir != migrateDir && !slices.Contains(slowDirs(), dir) {
				chosen[dir] = true
			}
		}
		p.reasons = append(p.reasons, "runs every database test but those of "+
			strings.Join(slowDirs(), ", ")+": "+file+" is changed")
	}
	var filtered [][]string
	switch {
	case selected.all != "":
		chosen[migrateDir] = true
		p.reasons = append(p.reasons, "runs every test of "+migrateDir+": "+selected.all)
	case len(selected.names) > 0:
		filtered = append(filtered, selected.run(migrateDir))
		p.reasons = append(p.reasons, fmt.Sprintf("runs %d tests of %s", len(selected.names), migrateDir))
	}
	for _, dir := range slowDirs() {
		slow, err := selectSlowTests(root, dir, slowChanges[dir])
		if err != nil {
			return plan{}, err
		}
		switch {
		case slow.all != "":
			chosen[dir] = true
			p.reasons = append(p.reasons, "runs every test of "+dir+": "+slow.all)
		case len(slow.names) > 0:
			filtered = append(filtered, slow.run(dir))
			p.reasons = append(p.reasons, fmt.Sprintf("runs %d tests of %s", len(slow.names), dir))
		}
	}

	whole := slices.DeleteFunc(slices.Clone(pkgs), func(pkg string) bool {
		return !chosen[strings.TrimPrefix(pkg, module)]
	})
	// A `go test` without a package tests the current directory, so an empty list is no line.
	if len(whole) > 0 {
		p.runs = append(p.runs, whole)
	}
	p.runs = append(p.runs, filtered...)
	if len(p.runs) == 0 {
		p.reasons = append(p.reasons, "no test to run")
	}
	return p, nil
}
