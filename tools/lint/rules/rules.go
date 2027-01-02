// Package rules holds the analyzers of the code rules that no golangci-lint linter expresses.
//
// Each rule is a constructor, because a package-level variable is not allowed. An analyzer skips
// a generated file (`ast.IsGenerated`) and reports a position and a message. The directory a rule
// depends on is the directory of the package relative to the module root.
package rules

import (
	"go/ast"
	"go/token"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// modulePath is the import path prefix of the module.
const modulePath = "github.com/lablup/backend.ai/"

// All returns the analyzers of the rules.
func All() []*analysis.Analyzer {
	return []*analysis.Analyzer{
		PackageVar(),
		Goroutine(),
		NameConversion(),
		AnyUse(),
		SiblingImport(),
		StandardOperation(),
		LayerImport(),
		UngatedEntry(),
	}
}

type finding struct {
	pos token.Pos
	msg string
}

// pkgDir returns the slash-separated directory of the package relative to the module root,
// "." for the root.
func pkgDir(pass *analysis.Pass) string {
	path := strings.TrimSuffix(pass.Pkg.Path(), "_test")
	rel, found := strings.CutPrefix(path, modulePath)
	if !found {
		return strings.TrimSuffix(path, "/")
	}
	return rel
}

func isTestFile(pass *analysis.Pass, file *ast.File) bool {
	return strings.HasSuffix(pass.Fset.Position(file.Pos()).Filename, "_test.go")
}

// files returns the files of the package that are not generated, without the test files when
// skipTests is set.
func files(pass *analysis.Pass, skipTests bool) []*ast.File {
	var out []*ast.File
	for _, file := range pass.Files {
		if ast.IsGenerated(file) || skipTests && isTestFile(pass, file) {
			continue
		}
		out = append(out, file)
	}
	return out
}

func report(pass *analysis.Pass, found []finding) {
	for _, f := range found {
		pass.Reportf(f.pos, "%s", f.msg)
	}
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// methodCall returns the selector `x.M` of a call `x.M(...)`: X is the receiver
// expression and Sel the method name.
func methodCall(e ast.Expr) (*ast.SelectorExpr, bool) {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return sel, ok
}
