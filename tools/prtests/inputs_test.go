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

// integration reports whether the file is built only with the tag integration.
func integration(file *ast.File) bool {
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, c := range group.List {
			expr, err := constraint.Parse(c.Text)
			if err == nil && !expr.Eval(func(tag string) bool { return tag != "integration" }) {
				return true
			}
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
		var visit func(ast.Node) bool
		visit = func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.ImportSpec:
				return false
			case *ast.AssignStmt:
				for _, r := range s.Rhs {
					ast.Inspect(r, visit)
				}
				for i, l := range s.Lhs {
					ident, ok := l.(*ast.Ident)
					if !ok {
						continue
					}
					delete(env, ident.Name)
					if len(s.Lhs) != len(s.Rhs) {
						continue
					}
					if v, ok := eval(s.Rhs[i], env); ok {
						env[ident.Name] = v
					}
				}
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
// in the first table has to list its inputs, and a read of the root needs the package in either
// table.
func unlisted(reads []outside, tables []comparing, inputs []pathInput) []string {
	var out []string
	for _, r := range reads {
		whole := slices.ContainsFunc(tables, func(c comparing) bool { return c.dir == r.dir && c.tests == nil })
		listed := slices.ContainsFunc(inputs, func(in pathInput) bool {
			return slices.Contains(in.dirs, r.dir) && (r.path == "." || covers(in.path, r.path))
		})
		if whole || listed {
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

// The tables name packages, inputs and tests that exist.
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
	write(t, root, "internal/new/b_test.go", "//go:build integration\n\npackage new\n\nvar p = \"../../sqlc.yaml\"\n")

	reads := outsideReads(t, root)
	var paths []string
	for _, r := range reads {
		paths = append(paths, r.path)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	// "../.." of internal/new is the root; ".." is not.
	want := []string{".", "api/openapi.yaml", "migrations", "seeds"}
	if !slices.Equal(paths, want) {
		t.Fatalf("paths = %q, want %q", paths, want)
	}

	messages := unlisted(reads, nil, nil)
	if len(messages) != len(want) || !strings.Contains(strings.Join(messages, "\n"),
		`add {"seeds", "internal/new"} to pathInputs`) {
		t.Errorf("messages:\n%s", strings.Join(messages, "\n"))
	}
	if got := unlisted(reads, []comparing{{dir: "internal/new"}}, nil); got != nil {
		t.Errorf("a whole comparing package: %q", got)
	}
	// Named tests do not cover what other tests of the package read.
	named := []comparing{{dir: "internal/new", tests: []string{"TestA"}}}
	if got := unlisted(reads, named, nil); len(got) != len(want) {
		t.Errorf("a named comparing package: %q", got)
	}
	var inputs []pathInput
	for _, p := range []string{"api", "migrations", "seeds"} {
		inputs = append(inputs, pathInput{p, []string{"internal/new"}})
	}
	if got := unlisted(reads, nil, inputs); got != nil {
		t.Errorf("listed inputs: %q", got)
	}
}

func TestInputRuns(t *testing.T) {
	short := func(runs [][]string) []string {
		var out []string
		for _, run := range runs {
			out = append(out, strings.ReplaceAll(strings.Join(run, " "), module, ""))
		}
		return out
	}
	const (
		always = "internal/domain/permission internal/domain/recipe tools/figure " +
			"tools/internal/codemap tools/lint/rules tools/prtests"
		// The comparing tests of internal/manager/app that need no database.
		manager = "-run ^(TestAppConfigSeedFilesOfTheRepositoryAreValid|TestEveryGeneratedInputIsValidatedWithoutPanic|" +
			"TestEveryPathOfTheTagsIsRouted|TestEveryRESTTagHasAGeneratedServerInTheTest|" +
			"TestMetricPresetSeedFilesOfTheRepositoryAreValid|TestRolePresetSeedFilesOfTheRepositoryAreValid|" +
			"TestRuntimeVariantSeedFilesOfTheRepositoryAreValid|TestSchemaInputExclusionsAreGroupedByEntity|" +
			"TestSchemaInputsAreAccepted|TestUserOwnerSeedGivesEveryOperationOnACredential)$ internal/manager/app"
	)
	cases := []struct {
		name    string
		changes []change
		want    []string
	}{
		{"deleted store package", []change{{deleted, "internal/store/api/gone/store.go"}}, []string{
			"internal/domain/permission internal/domain/recipe internal/store/common/sql tools/figure " +
				"tools/internal/codemap tools/lint/rules tools/prtests",
			manager,
		}},
		{"new GraphQL input", []change{{"M", "api/graphql/domain.graphqls"}}, []string{
			"internal/domain/permission internal/domain/recipe tools/apischema tools/figure " +
				"tools/internal/codemap tools/lint/rules tools/prtests",
			manager,
		}},
		{"metric preset seed", []change{{"M", "seeds/manager/metric_preset/a.yaml"}}, []string{
			"internal/dbtest/migrationtest internal/domain/permission internal/domain/recipe internal/manager/app " +
				"internal/service/metricpreset internal/store/common/migrate tools/figure tools/internal/codemap " +
				"tools/lint/rules tools/prtests",
		}},
		{"path that only starts alike", []change{{"M", "sqlc.yaml.md"}}, []string{always, manager}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := short(inputRuns(tc.changes)); !slices.Equal(got, tc.want) {
				t.Errorf("runs:\n%q\nwant:\n%q", got, tc.want)
			}
		})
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
