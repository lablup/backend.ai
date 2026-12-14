package rules

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
)

// routineDir is the only directory that may start goroutines in non-test code.
const routineDir = "internal/routine"

// Goroutine rejects a `go` statement and a call of a `Go` or `TryGo` method whose one
// argument is a function (sync.WaitGroup, errgroup.Group) in non-test code outside
// routineDir. routine.Group.Go takes a routine.Routine, not a function, so it is not matched.
func Goroutine() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "goroutine",
		Doc:  "reports a goroutine start outside " + routineDir,
		Run: func(pass *analysis.Pass) (any, error) {
			if pkgDir(pass) == routineDir {
				return nil, nil
			}
			for _, file := range files(pass, true) {
				ast.Inspect(file, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.GoStmt:
						pass.Reportf(n.Pos(), "go statement outside %s", routineDir)
					case *ast.CallExpr:
						if sel, ok := methodCall(n); ok && (sel.Sel.Name == "Go" || sel.Sel.Name == "TryGo") && len(n.Args) == 1 && isFunc(pass, n.Args[0]) {
							pass.Reportf(n.Pos(), "%s call outside %s", sel.Sel.Name, routineDir)
						}
					}
					return true
				})
			}
			return nil, nil
		},
	}
}

// isFunc reports whether e has a function type.
func isFunc(pass *analysis.Pass, e ast.Expr) bool {
	t := pass.TypesInfo.TypeOf(e)
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Signature)
	return ok
}
