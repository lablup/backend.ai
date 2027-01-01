package main

import (
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const repository = "../.."

// outside is a path a package reads or a package it imports, which the tables have to hold.
type outside struct {
	file string
	dir  string
	// path is from the root of the repository; "." is the root.
	path string
}

// outsideReads returns what the test files under root read outside their package: every string
// that is a relative path to a file or directory of the repository, and the migrations package.
// A test file with the build tag integration is left out: no pull request runs it.
func outsideReads(t *testing.T, root string) []outside {
	t.Helper()
	packages := map[string][]*ast.File{}
	names := map[*ast.File]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if file != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				name == "testdata" || name == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		parsed, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		if integration(parsed) {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		packages[path.Dir(rel)] = append(packages[path.Dir(rel)], parsed)
		names[parsed] = rel
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var found []outside
	for _, dir := range slices.Sorted(maps.Keys(packages)) {
		consts := constants(packages[dir])
		for _, file := range packages[dir] {
			name := names[file]
			if !strings.HasSuffix(name, "_test.go") {
				continue
			}
			for _, spec := range file.Imports {
				if spec.Path.Value == strconv.Quote(module+migrationsDir) {
					found = append(found, outside{name, dir, migrationsDir})
				}
			}
			for _, value := range values(file, consts) {
				if p, ok := resolve(root, dir, value); ok {
					found = append(found, outside{name, dir, p})
				}
			}
		}
	}
	return found
}

// integration reports whether no build without the tag integration holds the file, whatever the
// other tags are.
func integration(file *ast.File) bool {
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, c := range group.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			if expr, err := constraint.Parse(c.Text); err == nil && !builtWithoutIntegration(expr) {
				return true
			}
		}
	}
	return false
}

// builtWithoutIntegration reports whether some set of tags without integration satisfies expr.
func builtWithoutIntegration(expr constraint.Expr) bool {
	var tags []string
	// Eval asks for every tag of the expression.
	expr.Eval(func(tag string) bool {
		if tag != "integration" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
		return false
	})
	for set := range 1 << len(tags) {
		if expr.Eval(func(tag string) bool {
			i := slices.Index(tags, tag)
			return i >= 0 && set&(1<<i) != 0
		}) {
			return true
		}
	}
	return false
}

// constants is the string constants and variables of the package level that are known without
// running the code.
func constants(files []*ast.File) map[string]string {
	var specs []*ast.ValueSpec
	for _, file := range files {
		for _, decl := range file.Decls {
			if d, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range d.Specs {
					if s, ok := spec.(*ast.ValueSpec); ok {
						specs = append(specs, s)
					}
				}
			}
		}
	}
	env := map[string]string{}
	// A constant may name another one that is declared later.
	for range 3 {
		for _, s := range specs {
			for i, name := range s.Names {
				if i >= len(s.Values) {
					break
				}
				if v, ok := eval(s.Values[i], env); ok {
					env[name.Name] = v
				}
			}
		}
	}
	return env
}

// eval returns the value of a string expression. For a concatenation and for Join it returns the
// known leading part when the rest is not known.
func eval(expr ast.Expr, env map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(e.Value)
		return v, err == nil
	case *ast.Ident:
		v, ok := env[e.Name]
		return v, ok
	case *ast.ParenExpr:
		return eval(e.X, env)
	case *ast.BinaryExpr:
		left, ok := eval(e.X, env)
		if e.Op != token.ADD || !ok {
			return "", false
		}
		right, _ := eval(e.Y, env)
		return left + right, true
	case *ast.CallExpr:
		fn, ok := e.Fun.(*ast.SelectorExpr)
		if !ok {
			return "", false
		}
		pkg, ok := fn.X.(*ast.Ident)
		if !ok || (pkg.Name != "filepath" && pkg.Name != "path") {
			return "", false
		}
		if fn.Sel.Name == "FromSlash" && len(e.Args) == 1 {
			return eval(e.Args[0], env)
		}
		if fn.Sel.Name != "Join" {
			return "", false
		}
		var parts []string
		for _, arg := range e.Args {
			v, ok := eval(arg, env)
			if !ok {
				break
			}
			parts = append(parts, v)
		}
		return path.Join(parts...), len(parts) > 0
	}
	return "", false
}

// values returns the strings of a file, with the local variables of each declaration followed.
func values(file *ast.File, consts map[string]string) []string {
	var out []string
	for _, decl := range file.Decls {
		env := maps.Clone(consts)
		// declare follows the values given to names; a name with an unknown value is forgotten.
		declare := func(names, values []ast.Expr) {
			known := map[string]string{}
			for i, name := range names {
				ident, ok := name.(*ast.Ident)
				if !ok {
					continue
				}
				if len(names) == len(values) {
					if v, ok := eval(values[i], env); ok {
						known[ident.Name] = v
					}
				}
				delete(env, ident.Name)
			}
			maps.Copy(env, known)
		}
		var visit func(ast.Node) bool
		visit = func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.ImportSpec:
				return false
			case *ast.AssignStmt:
				for _, r := range s.Rhs {
					ast.Inspect(r, visit)
				}
				declare(s.Lhs, s.Rhs)
				return false
			case *ast.ValueSpec:
				var names []ast.Expr
				for _, name := range s.Names {
					names = append(names, name)
				}
				for _, v := range s.Values {
					ast.Inspect(v, visit)
				}
				declare(names, s.Values)
				return false
			case *ast.BasicLit, *ast.BinaryExpr, *ast.CallExpr:
				if v, ok := eval(s.(ast.Expr), env); ok {
					out = append(out, v)
					return false
				}
			}
			return true
		}
		ast.Inspect(decl, visit)
	}
	return out
}

// resolve returns the path from the root a relative path of the package dir names, when it leaves
// the package and exists. A bare "..", "../.." and so on counts only when it names the root:
// tests use it as a bad input too.
func resolve(root, dir, value string) (string, bool) {
	// The directory a glob pattern searches.
	if i := strings.IndexAny(value, "*?["); i >= 0 {
		value = value[:strings.LastIndexByte(value[:i], '/')+1]
	}
	clean := path.Clean(value)
	if clean != ".." && !strings.HasPrefix(clean, "../") {
		return "", false
	}
	target := path.Join(dir, clean)
	if target == ".." || strings.HasPrefix(target, "../") || covers(dir, target) {
		return "", false
	}
	if strings.Trim(clean, "./") == "" && target != "." {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(root, target)); err != nil {
		return "", false
	}
	return target, true
}

// unlisted returns a message for each read the tables do not hold. A package whose tests are named
// in the first table has to mark the paths they read or list its inputs, and a read of the root
// needs the package in either table.
func unlisted(reads []outside, tables []comparing, inputs []pathInput) []string {
	var out []string
	for _, r := range reads {
		always := slices.ContainsFunc(tables, func(c comparing) bool {
			return c.dir == r.dir && (c.tests == nil ||
				slices.ContainsFunc(c.reads, func(read string) bool { return covers(read, r.path) }))
		})
		listed := slices.ContainsFunc(inputs, func(in pathInput) bool {
			return slices.Contains(in.dirs, r.dir) && (r.path == "." || covers(in.path, r.path))
		})
		if always || listed {
			continue
		}
		input := r.path
		if input == "." {
			input = "<the path it reads>"
		}
		out = append(out, r.file+" reads "+r.path+" outside its package: add {"+strconv.Quote(input)+
			", "+strconv.Quote(r.dir)+"} to pathInputs, or "+strconv.Quote(r.dir)+
			" to comparingTests, in tools/prtests/inputs.go")
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// A test that reads outside its package is in a table, or a pull request that changes only what it
// reads skips it.
func TestEveryOutsideReadIsListed(t *testing.T) {
	for _, message := range unlisted(outsideReads(t, repository), comparingTests(), pathInputs()) {
		t.Error(message)
	}
}

// The tables name packages, inputs, reads and tests that exist.
func TestTablesNameWhatExists(t *testing.T) {
	var dirs []string
	for _, c := range comparingTests() {
		dirs = append(dirs, c.dir)
		files, err := parseTests(repository, c.dir)
		if err != nil {
			t.Fatal(err)
		}
		var tests []string
		for _, f := range files {
			tests = append(tests, f.tests...)
		}
		for _, read := range c.reads {
			if _, err := os.Stat(filepath.Join(repository, read)); err != nil {
				t.Errorf("comparingTests: %v", err)
			}
		}
		for _, name := range c.tests {
			if !slices.Contains(tests, name) {
				t.Errorf("comparingTests: %s has no test %s", c.dir, name)
			}
		}
	}
	for _, in := range pathInputs() {
		dirs = append(dirs, in.dirs...)
		if _, err := os.Stat(filepath.Join(repository, in.path)); err != nil {
			t.Errorf("pathInputs: %v", err)
		}
	}
	for _, dir := range dirs {
		if files, err := parseTests(repository, dir); err != nil || len(files) == 0 {
			t.Errorf("%s has no test file: %v", dir, err)
		}
	}
}

func TestOutsideReadsOfANewTest(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"seeds/a.yaml", "api/openapi.yaml", "sqlc.yaml", "internal/x/doc.go"} {
		write(t, root, name, "package x\n")
	}
	write(t, root, "internal/new/consts.go", "package new\n\nconst apiDir = \"api\"\n")
	write(t, root, "internal/new/a_test.go", `package new

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/lablup/backend.ai/migrations"
)

func TestA(t *testing.T) {
	root := filepath.Join("..", "..")
	os.ReadFile(filepath.Join(root, apiDir, "openapi.yaml"))
	os.ReadFile("../../seeds/" + t.Name())
	os.ReadFile("../none")
	os.ReadFile("testdata/x")
	_ = []string{"..", "../.."}
}
`)
	write(t, root, "internal/new/b_test.go", "//go:build integration && linux\n\npackage new\n\nvar p = \"../../sqlc.yaml\"\n")
	// A file a run without the tag integration builds is read, a negated tag included.
	for name, tags := range map[string]string{"not_integration": "!integration", "not_race": "!race", "either": "integration || linux"} {
		write(t, root, name+".txt", "x\n")
		write(t, root, "internal/new/"+name+"_test.go",
			"//go:build "+tags+"\n\npackage new\n\nvar "+name+" = \"../../"+name+".txt\"\n")
	}
	write(t, root, "local.txt", "x\n")
	write(t, root, "declared.txt", "x\n")
	write(t, root, "internal/new/local_test.go", `package new

import "path/filepath"

func local() {
	const dir = "../.."
	var file = filepath.Join(dir, "local.txt")
	var prefix string = "../../"
	_ = prefix + "declared.txt"
	_ = file
}
`)

	reads := outsideReads(t, root)
	var paths []string
	for _, r := range reads {
		paths = append(paths, r.path)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	// "../.." of internal/new is the root; ".." is not.
	want := []string{
		".", "api/openapi.yaml", "declared.txt", "either.txt", "local.txt", "migrations",
		"not_integration.txt", "not_race.txt", "seeds",
	}
	if !slices.Equal(paths, want) {
		t.Fatalf("paths = %q, want %q", paths, want)
	}

	messages := unlisted(reads, nil, nil)
	// One for each file and path.
	const found = 10
	if len(messages) != found || !strings.Contains(strings.Join(messages, "\n"),
		`add {"seeds", "internal/new"} to pathInputs`) {
		t.Errorf("messages:\n%s", strings.Join(messages, "\n"))
	}
	if got := unlisted(reads, []comparing{{dir: "internal/new"}}, nil); got != nil {
		t.Errorf("a whole comparing package: %q", got)
	}
	// Named tests do not cover what other tests of the package read.
	named := []comparing{{dir: "internal/new", tests: []string{"TestA"}}}
	if got := unlisted(reads, named, nil); len(got) != found {
		t.Errorf("a named comparing package: %q", got)
	}
	marked := []comparing{{dir: "internal/new", tests: []string{"TestA"}, reads: []string{"seeds", "api"}}}
	left := strings.Join(unlisted(reads, marked, nil), "\n")
	if strings.Contains(left, "reads seeds ") || strings.Contains(left, "reads api/openapi.yaml ") ||
		!strings.Contains(left, "reads local.txt ") {
		t.Errorf("the reads of named tests:\n%s", left)
	}
	var inputs []pathInput
	for _, p := range []string{
		"api", "declared.txt", "either.txt", "local.txt", "migrations", "not_integration.txt", "not_race.txt", "seeds",
	} {
		inputs = append(inputs, pathInput{p, []string{"internal/new"}})
	}
	if got := unlisted(reads, nil, inputs); got != nil {
		t.Errorf("listed inputs: %q", got)
	}
}

func TestInputRuns(t *testing.T) {
	short := func(run []string) string { return strings.ReplaceAll(strings.Join(run, " "), module, "") }
	const always = "internal/domain/permission internal/domain/recipe tools/figure " +
		"tools/internal/codemap tools/lint/rules tools/prtests"
	cases := []struct {
		name    string
		changes []change
		whole   string
	}{
		{"deleted store package", []change{{deleted, "internal/store/api/gone/store.go"}},
			"internal/domain/permission internal/domain/recipe internal/store/common/sql tools/figure " +
				"tools/internal/codemap tools/lint/rules tools/prtests"},
		{"new GraphQL input", []change{{"M", "api/graphql/domain.graphqls"}},
			"internal/domain/permission internal/domain/recipe tools/apischema tools/figure " +
				"tools/internal/codemap tools/lint/rules tools/prtests"},
		{"metric preset seed", []change{{"M", "seeds/manager/metric_preset/a.yaml"}},
			"internal/dbtest/migrationtest internal/domain/permission internal/domain/recipe " +
				"internal/service/metricpreset internal/store/common/migrate tools/figure tools/internal/codemap " +
				"tools/lint/rules tools/prtests"},
		// The named tests that read them run, not the whole of internal/manager/app.
		{"REST schema", []change{{"M", "internal/api/rest/agents/gen/a.go"}, {"M", "api/openapi.yaml"}}, always},
		{"path that only starts alike", []change{{"M", "sqlc.yaml.md"}}, always},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runs := inputRuns(tc.changes, nil)
			if len(runs) != 2 {
				t.Fatalf("runs = %q, want the whole packages and the named tests", runs)
			}
			if got := short(runs[0]); got != tc.whole {
				t.Errorf("whole packages:\n%s\nwant:\n%s", got, tc.whole)
			}
			named := short(runs[1])
			for _, want := range []string{"TestSchemaInputsAreAccepted", " internal/manager/app "} {
				if !strings.Contains(named, want) {
					t.Errorf("named tests have no %q:\n%s", want, named)
				}
			}
		})
	}
}

// A new entity type has to fail the tests that compare the entity types with a list.
func TestTheComparingTestsOfAnEntityTypeRun(t *testing.T) {
	runs := inputRuns([]change{{"M", "internal/domain/permission/matrix.go"}}, nil)
	named := runs[len(runs)-1]
	pattern := regexp.MustCompile(named[1])
	for dir, test := range map[string]string{
		"internal/store/api/entityshare": "TestSelectTargetNamesCoversEveryEntityTypeOfAShare",
		"internal/api/graphql/resolver":  "TestEveryEntityTypeAShareMayNameHasANodeLoaderOrIsExcluded",
	} {
		if !slices.Contains(named, module+dir) || !pattern.MatchString(test) {
			t.Errorf("%s of %s does not run: %q", test, dir, named)
		}
	}
}

// `prtests inputs` of a commit that cannot be compared runs every input.
func TestRunInputsWithoutABase(t *testing.T) {
	var runs, reasons strings.Builder
	out := output{runs: &runs, reasons: &reasons}
	if err := run(t.Context(), t.TempDir(), []string{"inputs", "HEAD"}, out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runs.String(), module+"tools/migrationdeps") || !strings.Contains(reasons.String(), "every input") {
		t.Errorf("runs:\n%s\nreasons:\n%s", runs.String(), reasons.String())
	}
}
