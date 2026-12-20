package rules

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// entityDir is the directory of the entity kinds and the name types. The subdirectories of
// an entity (`internal/domain/entity/<entity>`) hold the types of that entity.
const entityDir = "internal/domain/entity"

// inEntityTree reports whether a package directory is entityDir or a subdirectory of it.
func inEntityTree(dir string) bool {
	return dir == entityDir || strings.HasPrefix(dir, entityDir+"/")
}

// NameConversion rejects a conversion of a non-constant to a name type of the entity package
// (a type with a `KeyName` method), outside the `Parse<Name>` function of that type. A constant
// is a string literal, a name declared with `const` in the file, a sum or a parenthesis of those.
func NameConversion() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "nameconversion",
		Doc:  "reports a conversion of a non-constant to a name type of the entity package",
		Run: func(pass *analysis.Pass) (any, error) {
			for _, file := range files(pass, false) {
				consts := constNames(file)
				for _, decl := range file.Decls {
					owner := ""
					if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
						owner = fn.Name.Name
					}
					ast.Inspect(decl, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok || len(call.Args) != 1 {
							return true
						}
						target, ok := conversionTarget(pass, call)
						if !ok || target.pkg == pass.Pkg.Path() && owner == "Parse"+target.name || isConstString(call.Args[0], consts) {
							return true
						}
						pass.Reportf(call.Pos(), "conversion to %s of a value that is not a constant; use Parse%s", target.name, target.name)
						return true
					})
				}
			}
			return nil, nil
		},
	}
}

// nameType is a name type and the path of the package that declares it.
type nameType struct{ name, pkg string }

// conversionTarget returns the name type of a conversion call `T(x)`.
func conversionTarget(pass *analysis.Pass, call *ast.CallExpr) (nameType, bool) {
	tv, ok := pass.TypesInfo.Types[call.Fun]
	if !ok || !tv.IsType() {
		return nameType{}, false
	}
	named, ok := tv.Type.(*types.Named)
	if !ok || named.Obj().Pkg() == nil || !inEntityTree(strings.TrimPrefix(named.Obj().Pkg().Path(), modulePath)) {
		return nameType{}, false
	}
	if types.NewMethodSet(named).Lookup(named.Obj().Pkg(), "KeyName") == nil {
		return nameType{}, false
	}
	return nameType{named.Obj().Name(), named.Obj().Pkg().Path()}, true
}

// constNames returns the names a file declares with `const`, at any level.
func constNames(file *ast.File) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if gen, ok := n.(*ast.GenDecl); ok && gen.Tok == token.CONST {
			for _, spec := range gen.Specs {
				for _, id := range spec.(*ast.ValueSpec).Names {
					out[id.Name] = true
				}
			}
		}
		return true
	})
	return out
}

// isConstString reports a string literal, a name declared with const and a sum or a
// parenthesis of those.
func isConstString(e ast.Expr, consts map[string]bool) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.Ident:
		return consts[e.Name]
	case *ast.ParenExpr:
		return isConstString(e.X, consts)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && isConstString(e.X, consts) && isConstString(e.Y, consts)
	}
	return false
}
