package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// testFile is what a test file declares and uses.
type testFile struct {
	path string
	// external reports a file of the external test package.
	external bool
	tests    []string
	// declares is the other package level names, and the receiver types of its methods.
	declares []string
	// uses is the names the file does not declare itself.
	uses     []string
	testMain bool
}

// selection is the tests of a package to run: all of them, or names. Both empty is none.
type selection struct {
	all   string
	names []string
}

// run returns the arguments of `go test` for the names of the package of dir.
func (s selection) run(dir string) []string {
	return []string{"-run", "^(" + strings.Join(s.names, "|") + ")$", module + dir}
}

// selectSlowTests returns the tests of the slow package of dir that its changes ask for: those of
// the changed test files and of the files that use what these declare, directly or through another
// file. A change of the code of the package asks for none.
func selectSlowTests(root, dir string, changes []change) (selection, error) {
	affected := map[string]bool{}
	for _, c := range changes {
		switch {
		case !strings.HasSuffix(c.path, ".go") || strings.Contains(c.path, "/testdata/"):
			return selection{all: "the tests may read " + c.path}, nil
		case !strings.HasSuffix(c.path, "_test.go"):
		case c.status == deleted:
			return selection{all: "a test file is deleted: " + c.path}, nil
		default:
			affected[c.path] = true
		}
	}
	if len(affected) == 0 {
		return selection{}, nil
	}
	files, err := parseTests(root, dir)
	if err != nil {
		return selection{}, err
	}
	for _, f := range files {
		if affected[f.path] && f.testMain {
			return selection{all: "TestMain of " + f.path + " is changed"}, nil
		}
	}
	for grew := true; grew; {
		grew = false
		for _, f := range files {
			if !affected[f.path] && usesAny(f, files, affected) {
				affected[f.path], grew = true, true
			}
		}
	}
	var names []string
	for _, f := range files {
		if affected[f.path] {
			names = append(names, f.tests...)
		}
	}
	slices.Sort(names)
	return selection{names: names}, nil
}

// usesAny reports whether user uses a declaration of one of the files of of. A method is not
// matched by its name, which many types share: a file that calls it gets the value from a use of
// the receiver type, which the declarations of the method's file hold.
func usesAny(user testFile, files []testFile, of map[string]bool) bool {
	return slices.ContainsFunc(files, func(f testFile) bool {
		return of[f.path] && slices.ContainsFunc(f.declares, func(name string) bool {
			// An external test package reaches an exported name of the package through a selector.
			return !strings.HasPrefix(name, ".") && (slices.Contains(user.uses, name) ||
				(user.external && !f.external && token.IsExported(name) && slices.Contains(user.uses, "."+name)))
		})
	})
}

// selectTests reads the test files of the checkout of root. It fails when a new migration has no
// test.
func selectTests(root string, changes migrateChanges) (selection, error) {
	files, err := parseTests(root, migrateDir)
	if err != nil {
		return selection{}, err
	}
	withServer, err := parseTests(root, migrationTestDir)
	if err != nil {
		return selection{}, err
	}
	numbered := regexp.MustCompile(`^TestMigration(\d{4})(\D|$)`)
	tested := map[string]bool{}
	for _, f := range slices.Concat(files, withServer) {
		for _, name := range f.tests {
			if m := numbered.FindStringSubmatch(name); m != nil {
				tested[m[1]] = true
			}
		}
	}
	for _, number := range changes.numbers {
		if !tested[number] {
			return selection{}, fmt.Errorf(
				"migration %s has no test: name one TestMigration%s... in %s (add it, or rename the tests of a renumbered migration)",
				number, number, migrateDir)
		}
	}
	if changes.all != "" {
		return selection{all: changes.all}, nil
	}
	if len(changes.numbers) == 0 && len(changes.testFiles) == 0 {
		return selection{}, nil
	}
	if shared := usedElsewhere(files, changes.testFiles); shared != "" {
		return selection{all: "the tests share " + shared}, nil
	}
	var names []string
	for _, f := range files {
		changed := slices.Contains(changes.testFiles, f.path)
		for _, name := range f.tests {
			m := numbered.FindStringSubmatch(name)
			if changed || m == nil || slices.Contains(changes.numbers, m[1]) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return selection{names: names}, nil
}

// usedElsewhere returns a declaration of a changed file that an unchanged file uses, or "".
func usedElsewhere(files []testFile, changed []string) string {
	for _, f := range files {
		if !slices.Contains(changed, f.path) {
			continue
		}
		if f.testMain {
			return "TestMain of " + f.path
		}
		for _, other := range files {
			if slices.Contains(changed, other.path) {
				continue
			}
			for _, name := range f.declares {
				if slices.Contains(other.uses, name) {
					return name + " of " + f.path
				}
			}
		}
	}
	return ""
}

// parseTests reads the test files of dir, whatever their build tags.
func parseTests(root, dir string) ([]testFile, error) {
	matches, err := filepath.Glob(filepath.Join(root, dir, "*_test.go"))
	if err != nil {
		return nil, fmt.Errorf("list the test files of %s: %w", dir, err)
	}
	fset := token.NewFileSet()
	files := make([]testFile, 0, len(matches))
	for _, match := range matches {
		parsed, err := parser.ParseFile(fset, match, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", match, err)
		}
		files = append(files, read(path.Join(dir, filepath.Base(match)), parsed))
	}
	return files, nil
}

func read(file string, parsed *ast.File) testFile {
	f := testFile{path: file, external: strings.HasSuffix(parsed.Name.Name, "_test")}
	for _, decl := range parsed.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			switch {
			case d.Recv != nil:
				// A method is used through a value, whose type the parser does not know, so it
				// is matched by its name.
				f.declares = append(f.declares, receiver(d), "."+d.Name.Name)
			case d.Name.Name == "TestMain":
				f.testMain = true
			case strings.HasPrefix(d.Name.Name, "Test"), strings.HasPrefix(d.Name.Name, "Fuzz"),
				strings.HasPrefix(d.Name.Name, "Example"):
				f.tests = append(f.tests, d.Name.Name)
			default:
				f.declares = append(f.declares, d.Name.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for _, name := range s.Names {
						f.declares = append(f.declares, name.Name)
					}
				case *ast.TypeSpec:
					f.declares = append(f.declares, s.Name.Name)
				}
			}
		}
	}
	for _, ident := range parsed.Unresolved {
		f.uses = append(f.uses, ident.Name)
	}
	ast.Inspect(parsed, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			f.uses = append(f.uses, "."+s.Sel.Name)
		}
		return true
	})
	return f
}

// receiver returns the name of the receiver type of a method.
func receiver(d *ast.FuncDecl) string {
	var name string
	ast.Inspect(d.Recv.List[0].Type, func(n ast.Node) bool {
		if ident, ok := n.(*ast.Ident); ok && name == "" {
			name = ident.Name
		}
		return true
	})
	return name
}
