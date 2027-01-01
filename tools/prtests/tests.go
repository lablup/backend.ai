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
	path  string
	tests []string
	// declares is the other package level names, and the receiver types of its methods.
	declares []string
	// uses is the names the file does not declare itself.
	uses     []string
	testMain bool
}

// selection is the tests of migrateDir to run: all of them, or names. Both empty is none.
type selection struct {
	all   string
	names []string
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
	f := testFile{path: file}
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
			case strings.HasPrefix(d.Name.Name, "Test"):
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
