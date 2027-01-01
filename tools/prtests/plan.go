package main

import (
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
)

// slowDirs is the packages a pull request leaves out unless it changes their test files.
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
		"internal/dbtest/testdb", "internal/dbtest/ruletest",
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

// changedSlowDirs returns the slow packages with a changed test file.
func changedSlowDirs(changes []change) []string {
	return slices.DeleteFunc(slowDirs(), func(dir string) bool {
		return !slices.ContainsFunc(changes, func(c change) bool {
			return path.Dir(c.path) == dir && strings.HasSuffix(c.path, "_test.go")
		})
	})
}

// decide returns the runs for the changes of a pull request; root is its checkout.
func decide(root string, pkgs []string, changes []change) (plan, error) {
	sorted, rewritten := sortChanges(changes)
	// A new migration needs its test whatever runs.
	selected, err := selectTests(root, sorted)
	if err != nil {
		return plan{}, err
	}
	if rewritten != "" {
		return everything(pkgs, "a merged migration is changed: "+rewritten), nil
	}

	left := []string{sqlDir}
	var p plan
	changed := changedSlowDirs(changes)
	for _, dir := range slowDirs() {
		if slices.Contains(changed, dir) {
			p.reasons = append(p.reasons, "runs "+dir+": its test files are changed")
			continue
		}
		left = append(left, dir)
		p.reasons = append(p.reasons, "leaves out "+dir)
	}
	var filtered []string
	switch {
	case selected.all != "":
		p.reasons = append(p.reasons, "runs every test of "+migrateDir+": "+selected.all)
	case len(selected.names) > 0:
		left = append(left, migrateDir)
		filtered = []string{"-run", "^(" + strings.Join(selected.names, "|") + ")$", module + migrateDir}
		p.reasons = append(p.reasons, fmt.Sprintf("runs %d tests of %s", len(selected.names), migrateDir))
	default:
		left = append(left, migrateDir)
		p.reasons = append(p.reasons, "leaves out "+migrateDir)
	}
	p.runs = [][]string{without(pkgs, left...)}
	if filtered != nil {
		p.runs = append(p.runs, filtered)
	}
	return p, nil
}
