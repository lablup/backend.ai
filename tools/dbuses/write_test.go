package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/tools/internal/migration"
)

const (
	testModule   = "example.com/m"
	testTemplate = "template t"
)

// fixture is a module of files in a temporary directory. A file whose name ends in _test.go is
// a test file of its package.
type fixture struct {
	t      *testing.T
	dir    string
	module module
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, dir: t.TempDir(), module: module{path: testModule, packages: map[string]goPackage{}, tests: map[string][]string{}}}
	f.module.root = f.dir
	f.file("internal/store/common/schema", "tables.go", `package schema
type Table string
const Users Table = "users"
const AgentsName = "agents.name"`)
	return f
}

func (f *fixture) file(pkg, name, src string) {
	dir := filepath.Join(f.dir, pkg)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
		f.t.Fatal(err)
	}
	path := testModule + "/" + pkg
	p := f.module.packages[path]
	p.Dir, p.ImportPath, p.Name = dir, path, filepath.Base(pkg)
	if strings.HasSuffix(name, "_test.go") {
		p.TestGoFiles = append(p.TestGoFiles, name)
	} else {
		p.GoFiles = append(p.GoFiles, name)
	}
	f.module.packages[path] = p
}

func (f *fixture) depend(pkg, dep string) {
	f.module.tests[testModule+"/"+pkg] = append(f.module.tests[testModule+"/"+pkg], testModule+"/"+dep)
}

// generate writes the file of the package and returns it, "" when there is none.
func (f *fixture) generate(pkg string) (string, error) {
	if _, err := f.scanner().write(testModule + "/" + pkg); err != nil {
		return "", err
	}
	out, err := os.ReadFile(filepath.Join(f.dir, pkg, generatedFile))
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(out), err
}

func (f *fixture) scanner() *scanner {
	s, err := newScanner(f.module, &migration.Hashes{
		Schema: "all",
		Tables: map[string]string{"users": "u", "agents": "a", "domains": "d", "kernels": "k"},
		Functions: map[string]migration.Function{
			"selected": {Tables: []string{"kernels"}},
			"run":      {All: true},
		},
		Others: []string{"user_view"},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	s.template = testTemplate
	return s
}

const storePackage = "internal/store/api/x"

// testFile is a test file of the store package that makes a database and runs body.
func testFile(body string) string {
	return `package x_test
import (
	"os"
	"testing"
	fp "path/filepath"
	"example.com/m/internal/dbtest"
	"example.com/m/internal/store/common/schema"
)
func TestX(t *testing.T) {
	pool := dbtest.New(t)
	` + body + `
}`
}

func TestWriteTables(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{name: "SQL literal", body: `q("SELECT 1 FROM users")`, want: []string{`"users u"`}},
		{name: "schema constants", body: `q(schema.Users, schema.AgentsName)`, want: []string{`"agents a"`, `"users u"`}},
		{name: "DB function", body: `q("SELECT public.selected(1) FROM domains")`, want: []string{`"domains d"`, `"kernels k"`}},
		{name: "appended table", body: `q("SELECT 1 FROM " + schema.Users)`, want: []string{`"users u"`}},
		{name: "appended variable of literals", body: `table := "users"
	table = "agents"
	q("SELECT 1 FROM " + table)`, want: []string{`"agents a"`, `"users u"`}},
		{name: "row lock", body: `q("SELECT 1 FROM users FOR UPDATE" + suffix)`, want: []string{`"users u"`}},
		{name: "DB function of unknown reads", body: `q("SELECT public.run() FROM users")`, want: []string{`"schema all"`, "function run"}},
		{name: "catalog", body: `q("SELECT 1 FROM pg_indexes, users")`, want: []string{`"schema all"`, "reads the catalog"}},
		{name: "information schema", body: `q("SELECT 1 FROM information_schema.columns")`, want: []string{`"schema all"`, "reads the catalog"}},
		{name: "file read", body: `src, _ := os.ReadFile(path)
	q("SELECT 1 FROM users", string(src))`, want: []string{`"schema all"`, "reads a file"}},
		{name: "file walk under another import name", body: `fp.WalkDir(root, visit)
	q("SELECT 1 FROM users")`, want: []string{`"schema all"`, "reads a file"}},
		{name: "files of a directory", body: `files := os.DirFS(dir)
	q("SELECT 1 FROM users", files)`, want: []string{`"schema all"`, "reads a file"}},
		{name: "SQL file named", body: `load("testdata/queries.sql")
	q("SELECT 1 FROM users")`, want: []string{`"schema all"`, "reads a file"}},
		{name: "sqlc.yaml named", body: `load(root, "sqlc.yaml")
	q("SELECT 1 FROM users")`, want: []string{`"schema all"`, "reads a file"}},
		{name: "no table", body: `q("SELECT 1")`, want: []string{`"schema all"`, "no table was found"}},
		{name: "appended parameter", body: `f := func(table string) { q("SELECT 1 FROM " + table) }
	f("users")`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended parameter with a default", body: `f := func(table string) {
		if table == "" {
			table = "users"
		}
		q("SELECT 1 FROM " + table)
	}
	f("")`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended scanned value", body: `table := "users"
	scan(&table)
	q("SELECT 1 FROM " + table)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended name of parts", body: `q("SELECT 1 FROM " + "domain" + suffix)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended variable extended", body: `table := "users"
	table += "_mounts"
	q("SELECT 1 FROM " + table)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended variable declared with a call", body: `var table = build()
	table = "users"
	q("SELECT 1 FROM " + table)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended schema constant extended", body: `q("SELECT 1 FROM " + string(schema.Users) + suffix)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "returned literal", body: `f := func() string { return "SELECT 1 FROM " }
	_ = f`, want: []string{`"schema all"`, "builds the name"}},
		{name: "constant literal", body: `const head = "SELECT 1 FROM "
	q(head + name)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "slice element", body: `q([]string{"SELECT 1 FROM ", name})`, want: []string{`"schema all"`, "builds the name"}},
		{name: "USING", body: `q("DELETE FROM users USING " + name)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "TRUNCATE", body: `q("TRUNCATE " + name)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "comma of a FROM list", body: `q("SELECT 1 FROM users u, " + name)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "format verb in a FROM list", body: `q(fmt.Sprintf("SELECT 1 FROM users, %s", name))`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended name of constant parts", body: `q("SELECT 1 FROM " + "dom" + "ains")`, want: []string{`"domains d"`}},
		{name: "appended subquery", body: `sub := "(SELECT 1 FROM users" + where + ")"
	q("SELECT 1 FROM " + sub)`, want: []string{`"users u"`}},
		{name: "relation with no hash", body: `q("SELECT 1 FROM users, user_view")`, want: []string{`"schema all"`, "no hash of its own"}},
		{name: "appended call", body: `q("UPDATE " + plural("user") + " SET a = 1")`, want: []string{`"schema all"`, "builds the name"}},
		{name: "appended rest of a name", body: `q("SELECT 1 FROM agent_" + kind)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "format verb", body: `q(fmt.Sprintf("INSERT INTO %s VALUES (1)", name))`, want: []string{`"schema all"`, "builds the name"}},
		{name: "literal passed on", body: `b.WriteString("DELETE FROM ")`, want: []string{`"schema all"`, "builds the name"}},
		{name: "identifier function outside the frame", body: `q("SELECT 1 FROM " + tableIdent(name))`, want: []string{`"schema all"`, "builds the name"}},
		{name: "element of a map literal", body: `table := map[int]string{1: "users", 2: "agents"}[n]
	q("SELECT 1 FROM " + table)`, want: []string{`"agents a"`, `"users u"`}},
		{name: "element of an element of a map literal", body: `table := map[int][2]string{1: {"users", "id"}, 2: {"agents", "name"}}[n]
	q("INSERT INTO " + table[0] + " (" + table[1] + ") VALUES (1)")`, want: []string{`"agents a"`, `"users u"`}},
		{name: "element of a map literal in place", body: `q("UPDATE " + map[int]string{1: "users", 2: "agents"}[n] + " SET a = 1")`, want: []string{`"agents a"`, `"users u"`}},
		{name: "range over a slice literal", body: `for _, table := range []string{"users", "agents"} {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"agents a"`, `"users u"`}},
		{name: "range over a variable of a slice literal", body: `tables := []string{"users", "agents"}
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}
	_ = len(tables)`, want: []string{`"agents a"`, `"users u"`}},
		{name: "range over the keys of a map", body: `cases := map[string]int{"users": 1, "agents": 2}
	for table := range cases {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"agents a"`, `"users u"`}},
		{name: "range over the values of a map", body: `for _, table := range map[int]string{1: "users", 2: "agents"} {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"agents a"`, `"users u"`}},
		{name: "field of a struct literal", body: `for _, c := range []struct{ table, column string }{{"users", "a"}, {table: "agents"}} {
		q("SELECT 1 FROM " + c.table + " WHERE a = 1")
	}`, want: []string{`"agents a"`, `"users u"`}},
		{name: "revoked role", body: `q("REVOKE pg_monitor FROM " + role)
	q("SELECT 1 FROM users")`, want: []string{`"users u"`}},
		{name: "slice with an element written", body: `tables := []string{"users"}
	tables[0] = name
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "slice passed to a function", body: `tables := []string{"users"}
	fill(tables)
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "slice under a second name", body: `tables := []string{"users"}
	other := tables
	other[0] = name
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "slice appended to", body: `tables := []string{"users"}
	tables = append(tables, name)
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "slice with an element that is no literal", body: `for _, table := range []string{"users", name} {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "range over a parameter", body: `f := func(tables []string) {
		for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}
	}
	_ = f`, want: []string{`"schema all"`, "builds the name"}},
		{name: "range over a call", body: `for _, table := range list("users") {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "index of a range over a slice", body: `for table := range []string{"users"} {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "field of a struct literal written", body: `for _, c := range []struct{ table string }{{"users"}} {
		c.table = name
		q("SELECT 1 FROM " + c.table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "field of a named struct", body: `for _, c := range []row{{"users"}} {
		q("SELECT 1 FROM " + c.table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "variable converted to itself", body: `table := "users"
	table = string(table)
	q("SELECT 1 FROM " + table)`, want: []string{`"schema all"`, "builds the name"}},
		{name: "variable shadowed by its own conversion", body: `table := "users"
	{
		table := string(table)
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "literal that holds its own element", body: `table := [1]string{"users"}
	table = [1]string{table[0]}
	q("SELECT 1 FROM " + table[0])`, want: []string{`"schema all"`, "builds the name"}},
		{name: "second name of a slice passed to a function", body: `tables := []string{"users"}
	other := tables
	fill(tables)
	for _, table := range other {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "inner slice passed to a function", body: `rows := [][]string{{"users"}}
	fill(rows[0])
	for _, r := range rows {
		q("SELECT 1 FROM " + r[0])
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "slice field passed to a function", body: `c := struct{ tables []string }{[]string{"users"}}
	fill(c.tables)
	for _, table := range c.tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "inner slice written through a range variable", body: `rows := [][]string{{"users"}}
	for _, w := range rows {
		w[0] = name
	}
	for _, r := range rows {
		q("SELECT 1 FROM " + r[0])
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "inner map passed to a function", body: `rows := []map[int]string{{1: "users"}}
	fill(rows[0])
	for _, r := range rows {
		q("SELECT 1 FROM " + r[1])
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "sliced array", body: `tables := [1]string{"users"}
	fill(tables[:])
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "sliced inner array", body: `rows := [][1]string{{"users"}}
	fill(rows[0][:])
	for _, r := range rows {
		q("SELECT 1 FROM " + r[0])
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "element assigned by a range", body: `tables := []string{"users"}
	for _, tables[0] = range names {
	}
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "element of a slice literal extended", body: `tables := []string{"users"}
	tables[0] += suffix
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "field of a struct literal extended", body: `for _, c := range []struct{ table string }{{"users"}} {
		c.table += suffix
		q("SELECT 1 FROM " + c.table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "embedded field before a positional one", body: `for _, c := range []struct {
		string
		table string
	}{{"users", name}} {
		q("SELECT 1 FROM " + c.table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "method of a named slice", body: `var tables list = []string{"users"}
	tables.set(name)
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "method value of a named slice", body: `var tables list = []string{"users"}
	set := tables.set
	set(name)
	for _, table := range tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "method of an element of a slice", body: `rows := [][1]string{{"users"}}
	rows[0].set(name)
	for _, r := range rows {
		q("SELECT 1 FROM " + r[0])
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "method value of an element of a slice", body: `rows := [][1]string{{"users"}}
	set := rows[0].set
	set(name)
	for _, r := range rows {
		q("SELECT 1 FROM " + r[0])
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "method of an array field of a struct", body: `c := struct{ tables list }{[1]string{"users"}}
	c.tables.set(name)
	for _, table := range c.tables {
		q("SELECT 1 FROM " + table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "method of a named struct", body: `for _, c := range []row{struct{ table string }{"users"}} {
		c.set(name)
		q("SELECT 1 FROM " + c.table)
	}`, want: []string{`"schema all"`, "builds the name"}},
		{name: "method of a named string", body: `var table label = "users"
	table.set(name)
	q("SELECT 1 FROM " + table)
	q("SELECT 1 FROM users")`, want: []string{`"schema all"`, "builds the name"}},
		{name: "field of a field of a struct literal", body: `rows := []struct{ c struct{ table string } }{{c: struct{ table string }{"users"}}}
	q("SELECT 1 FROM " + rows[0].c.table)`, want: []string{`"users u"`}},
		{name: "value after an opening parenthesis", body: `sub := "(" + name
	q("SELECT 1 FROM " + sub)
	q("SELECT 1 FROM users")`, want: []string{`"schema all"`, "builds the name"}},
		{name: "value after a parenthesis in place", body: `q("SELECT 1 FROM " + "(" + name + ")")
	q("SELECT 1 FROM users")`, want: []string{`"schema all"`, "builds the name"}},
		{name: "element of a range extended", body: `for _, table := range []string{"users"} {
		q("SELECT 1 FROM " + table + suffix)
	}`, want: []string{`"schema all"`, "builds the name"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			f.file(storePackage, "x_test.go", testFile(test.body))
			got, err := f.generate(storePackage)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range test.want {
				if !strings.Contains(got, want) {
					t.Errorf("no %s in\n%s", want, got)
				}
			}
			if lines := strings.Count(got, "\",\n") - strings.Count(got, `"template `); !strings.HasPrefix(test.want[0], `"schema`) && lines != len(test.want) {
				t.Errorf("%d lines, want %d:\n%s", lines, len(test.want), got)
			}
		})
	}
}

func TestWriteReadsTheDependencies(t *testing.T) {
	f := newFixture(t)
	const frame, seed, infra = "internal/store/api/search", "internal/dbtest/seed/minimum", "internal/dbtest/templatedb"
	f.file(storePackage, "x_test.go", `package x_test`)
	f.file("internal/store/api/x/xtest", "world.go", `package xtest
import "example.com/m/internal/dbtest"
func World() { dbtest.ReadOnly(nil) }`)
	f.file(frame, "search.go", `package search
func build(s spec) { from := tableIdent(s.table); q("SELECT 1 FROM " + from); q("SELECT 2 FROM " + s.fromSQL()) }`)
	f.file(seed, "minimum.go", "package minimum\nconst rows = `INSERT INTO domains VALUES (1)`")
	f.file(infra, "templatedb.go", "package templatedb\nconst q = `SELECT 1 FROM pg_database, agents`")
	f.depend(storePackage, "internal/store/api/x/xtest")
	f.depend(storePackage, frame)
	f.depend(storePackage, infra)
	f.file(storePackage, "y_test.go", `package x_test
const q = "SELECT 1 FROM users"`)

	got, err := f.generate(storePackage)
	if err != nil {
		t.Fatal(err)
	}
	// The rows of minimum and the builder of a template are not what a test reads.
	if strings.Contains(got, `"domains d"`) || !strings.Contains(got, `"users u"`) || strings.Contains(got, `"agents a"`) || strings.Contains(got, "schema all") {
		t.Errorf("got\n%s", got)
	}
}

func TestWriteOutsideTheStore(t *testing.T) {
	f := newFixture(t)
	f.file("internal/manager/app", "app_test.go", testFile(`q("SELECT 1 FROM users")`))
	got, err := f.generate("internal/manager/app")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{header, "package app_test\n", "func TestMain(m *testing.M) {", `"schema all"`, "outside internal/store", "m.Run()"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
}

func TestWriteKeepsTheBuildTag(t *testing.T) {
	f := newFixture(t)
	f.file("tests/integration", "a_test.go", "//go:build integration\n\n"+testFile(""))
	got, err := f.generate("tests/integration")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "//go:build integration\n\npackage") {
		t.Errorf("got\n%s", got)
	}
}

func TestWriteWithATestMain(t *testing.T) {
	const main = `package x
import "testing"
func TestMain(m *testing.M) { %s m.Run() }`
	f := newFixture(t)
	f.file(storePackage, "x_test.go", testFile(""))
	f.file(storePackage, "main_test.go", strings.Replace(main, "%s", "", 1))
	if _, err := f.generate(storePackage); err == nil || !strings.Contains(err.Error(), "useTables()") {
		t.Fatalf("error = %v, want one that asks for useTables()", err)
	}
	f = newFixture(t)
	f.file(storePackage, "x_test.go", testFile(""))
	f.file(storePackage, "main_test.go", strings.Replace(main, "%s", "useTables();", 1))
	got, err := f.generate(storePackage)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "package x\n") || !strings.Contains(got, "func useTables() {") || strings.Contains(got, "TestMain") {
		t.Errorf("got\n%s", got)
	}
}

func TestWriteRemovesTheStaleFile(t *testing.T) {
	f := newFixture(t)
	f.file(storePackage, "x_test.go", `package x_test`)
	f.file(storePackage, generatedFile, header+"package x_test")
	got, err := f.generate(storePackage)
	if err != nil || got != "" {
		t.Errorf("got %q, error %v, want no file", got, err)
	}
}

// The call takes the line of the template, with registered tables and with the whole schema.
func TestWriteTakesTheTemplate(t *testing.T) {
	for _, body := range []string{`q("SELECT 1 FROM users")`, `q("SELECT 1 FROM pg_indexes")`} {
		f := newFixture(t)
		f.file(storePackage, "x_test.go", testFile(body))
		got, err := f.generate(storePackage)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, `"`+testTemplate+`"`) {
			t.Errorf("%s: no line of the template in\n%s", body, got)
		}
	}
}
