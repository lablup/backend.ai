package rules

import (
	"go/ast"
	"go/token"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// embedDir is the only directory whose `//go:embed` variable is a package variable.
const embedDir = "migrations"

// PackageVar rejects every package-level var except an `Err` sentinel made with errors.New or
// fmt.Errorf and a `//go:embed` var in the embed directory.
func PackageVar() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "packagevar",
		Doc:  "reports a package-level variable",
		Run: func(pass *analysis.Pass) (any, error) {
			dir := pkgDir(pass)
			for _, file := range files(pass, false) {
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
						pass.Reportf(vs.Pos(), "package variable %s", names(vs))
					}
				}
			}
			return nil, nil
		},
	}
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
	sel, ok := methodCall(e)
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
		if strings.HasPrefix(c.Text, "//go:embed ") || strings.HasPrefix(c.Text, "//go:embed\t") {
			return true
		}
	}
	return false
}
