// Command codecheck fails when a Go file of the module breaks a code rule that
// golangci-lint cannot enforce without exceptions.
//
// Checks: blank imports (`import _ "pkg"`), `func init()`, package-level
// variables and `//go:embed`. A package-level variable is allowed only as an
// `Err` sentinel made with errors.New or fmt.Errorf, or as a `//go:embed`
// variable in the `migrations` directory. `//go:embed` is allowed only in the
// `migrations` directory. No file is exempt,
// a main package and a test file included. Skipped: generated files
// (`// Code generated ... DO NOT EDIT.`), `testdata` directories and directories
// starting with `.` or `_`.
//
// Usage, from the repository root:
//
//	go run ./tools/codecheck [root]
//
// To add a check, append a function to `checks()`.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A check returns one finding per violation in the file.
// dir is the slash-separated directory of the file relative to the root.
type check func(file *ast.File, dir string) []finding

type finding struct {
	pos token.Pos
	msg string
}

func checks() []check {
	return []check{blankImports, initFuncs, packageVars, embeds}
}

// embedDir is the only directory that may use `//go:embed`.
const embedDir = "migrations"

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	found, err := find(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "codecheck:", err)
		os.Exit(2)
	}
	for _, f := range found {
		fmt.Fprintln(os.Stderr, f)
	}
	if len(found) > 0 {
		fmt.Fprintf(os.Stderr, "codecheck: %d violation(s)\n", len(found))
		os.Exit(1)
	}
}

// find returns "<file>:<line>: <message>" for every violation under root.
func find(root string) ([]string, error) {
	var found []string
	fset := token.NewFileSet()
	generated := regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if isGenerated(file, generated) {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		for _, c := range checks() {
			for _, f := range c(file, dir) {
				found = append(found, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), fset.Position(f.pos).Line, f.msg))
			}
		}
		return nil
	})
	return found, err
}

// isGenerated reports the generated-file comment, which sits before the package clause.
func isGenerated(file *ast.File, generated *regexp.Regexp) bool {
	for _, group := range file.Comments {
		if group.Pos() >= file.Package {
			break
		}
		for _, c := range group.List {
			if generated.MatchString(c.Text) {
				return true
			}
		}
	}
	return false
}

func blankImports(file *ast.File, _ string) []finding {
	var out []finding
	for _, spec := range file.Imports {
		if spec.Name != nil && spec.Name.Name == "_" {
			out = append(out, finding{spec.Pos(), "blank import " + spec.Path.Value})
		}
	}
	return out
}

func initFuncs(file *ast.File, _ string) []finding {
	var out []finding
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "init" {
			out = append(out, finding{fn.Pos(), "func init"})
		}
	}
	return out
}

// packageVars reports every package-level var except an `Err` sentinel made
// with errors.New or fmt.Errorf and a `//go:embed` var in the embed directory.
func packageVars(file *ast.File, dir string) []finding {
	var out []finding
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if isErrSentinel(vs) || dir == embedDir && (hasEmbed(gen.Doc) || hasEmbed(vs.Doc)) {
				continue
			}
			out = append(out, finding{vs.Pos(), "package variable " + names(vs)})
		}
	}
	return out
}

func names(vs *ast.ValueSpec) string {
	parts := make([]string, len(vs.Names))
	for i, n := range vs.Names {
		parts[i] = n.Name
	}
	return strings.Join(parts, ", ")
}

func isErrSentinel(vs *ast.ValueSpec) bool {
	if len(vs.Values) != len(vs.Names) {
		return false
	}
	for i, n := range vs.Names {
		if !strings.HasPrefix(n.Name, "Err") || !isErrorCtor(vs.Values[i]) {
			return false
		}
	}
	return true
}

func isErrorCtor(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return pkg.Name == "errors" && sel.Sel.Name == "New" || pkg.Name == "fmt" && sel.Sel.Name == "Errorf"
}

func hasEmbed(group *ast.CommentGroup) bool {
	if group == nil {
		return false
	}
	for _, c := range group.List {
		if isEmbedDirective(c.Text) {
			return true
		}
	}
	return false
}

func isEmbedDirective(text string) bool {
	return strings.HasPrefix(text, "//go:embed ") || strings.HasPrefix(text, "//go:embed\t")
}

// embeds reports every `//go:embed` directive outside the embed directory.
func embeds(file *ast.File, dir string) []finding {
	if dir == embedDir {
		return nil
	}
	var out []finding
	for _, group := range file.Comments {
		for _, c := range group.List {
			if isEmbedDirective(c.Text) {
				out = append(out, finding{c.Pos(), "go:embed outside " + embedDir})
			}
		}
	}
	return out
}
