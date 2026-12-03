package rules

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
)

// ResultCount rejects a function, function literal, function type or interface method with
// three or more results unless they are `(T, bool, error)`.
func ResultCount() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "resultcount",
		Doc:  "reports a function with three or more results other than (T, bool, error)",
		Run: func(pass *analysis.Pass) (any, error) {
			for _, file := range files(pass, false) {
				ast.Inspect(file, func(n ast.Node) bool {
					ft, ok := n.(*ast.FuncType)
					if !ok || ft.Results == nil {
						return true
					}
					count := 0
					var results []ast.Expr
					for _, f := range ft.Results.List {
						k := max(len(f.Names), 1)
						count += k
						for range k {
							results = append(results, f.Type)
						}
					}
					if count >= 3 && (count > 3 || !isIdent(results[1], "bool") || !isIdent(results[2], "error")) {
						pass.Reportf(ft.Pos(), "%d results, want at most 2 or (T, bool, error)", count)
					}
					return true
				})
			}
			return nil, nil
		},
	}
}
