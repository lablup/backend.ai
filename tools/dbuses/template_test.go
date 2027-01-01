package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A change of what builds the template, and none of the migrations, changes the generated file.
func TestRunFollowsTheTemplateBuilder(t *testing.T) {
	const module = "github.com/lablup/backend.ai"
	const dep = "example.com/goose"
	root := t.TempDir()
	write := func(path, src string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	goMod := func(version string) {
		write("go.mod", "module "+module+"\n\ngo 1.27\n\nrequire "+dep+" "+version+"\n\nreplace "+dep+" => ./dep\n")
	}
	goMod("v1.0.0")
	write("dep/go.mod", "module "+dep+"\n\ngo 1.27\n")
	write("dep/goose.go", "package goose\n")
	write("migrations/migrations.go", "package migrations\n")
	write("migrations/0001_users.sql", "-- +goose Up\nCREATE TABLE users (id int);\n")
	write("internal/store/common/schema/tables.go", "package schema\ntype Table string\nconst Users Table = \"users\"\n")
	write("internal/dbtest/dbtest.go", "package dbtest\nimport \"testing\"\nfunc New(*testing.T) {}\nfunc Uses(...string) {}\n")
	write("internal/store/common/migrate/migrate.go", "package migrate\nimport _ \""+dep+"\"\n")
	write("internal/dbtest/templatedb/templatedb.go", "package templatedb\nimport _ \""+module+"/internal/store/common/migrate\"\n")
	write("tools/dbtemplate/main.go", "package main\nimport (\n_ \""+module+"/internal/dbtest/templatedb\"\n_ \""+module+"/migrations\"\n)\nfunc main() {}\n")
	write("internal/store/api/x/x_test.go", "package x_test\nimport (\n\"testing\"\n\""+module+"/internal/dbtest\"\n)\nfunc TestX(t *testing.T) { dbtest.New(t) }\n")
	t.Chdir(root)

	generated := func() string {
		t.Helper()
		allowed := map[string][]reason{"internal/store/api/x": {noTable}}
		if err := run(t.Context(), allowed); err != nil {
			t.Fatal(err)
		}
		out, err := os.ReadFile(filepath.Join(root, "internal/store/api/x", generatedFile))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	last := generated()
	for _, change := range []struct {
		name  string
		apply func()
	}{
		{"templatedb", func() {
			write("internal/dbtest/templatedb/version.go", "package templatedb\nconst builderVersion = 3\n")
		}},
		{"migrate", func() { write("internal/store/common/migrate/up.go", "package migrate\nfunc Up() {}\n") }},
		{"dbtemplate", func() { write("tools/dbtemplate/timeout.go", "package main\nconst timeout = 1\n") }},
		{"the version of a module", func() { goMod("v1.0.1") }},
	} {
		change.apply()
		next := generated()
		if next == last {
			t.Errorf("a change of %s leaves the generated file", change.name)
		}
		last = next
	}
}
