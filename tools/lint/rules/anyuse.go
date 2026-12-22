package rules

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// anyBoundaries lists the directories (slash-separated, relative to the root, exact match,
// no subdirectory) of non-test code that may use `any` where an external API requires it.
//
//   - internal/store/api/search: the arguments and the scan targets of pgx.
//   - internal/store/api/pipeline/checktx: the methods of the transaction of a check-only read take the
//     arguments of pgx as `any`.
//   - internal/api/graphql/resolver: the extensions map of a gqlgen error and its recover function.
//   - internal/api/graphql/scalar: gqlgen passes the input of a custom scalar to `UnmarshalGQL` as `any`.
//   - internal/api/validate: validator takes the input as `any`, and the strict server middleware
//     of oapi-codegen and the field middleware of gqlgen pass the request and the arguments as `any`.
//   - internal/runtime/kubernetes/informer: a client-go informer transform takes and returns the object as `any`.
//   - internal/service/modeldefinition: a user file of no fixed schema is decoded into `any`.
//
// No directory of `internal/domain`, `store/api/<entity>`,
// `store/worker/<entity>` or an entity api package is listed.
func anyBoundaries() []string {
	return []string{
		"internal/store/api/search",
		"internal/store/api/pipeline/checktx",
		"internal/api/graphql/resolver",
		"internal/api/graphql/scalar",
		"internal/api/validate",
		"internal/runtime/kubernetes/informer",
		"internal/service/modeldefinition",
	}
}

// AnyUse rejects `any` and `interface{}` (an interface with no method and no type set) in
// non-test code of internal/ and cmd/ outside anyBoundaries. A generic constraint (`[T any]`) and
// a method `Scan(any) error` are allowed. A name `any` that the code declares (a variable, a
// parameter) is not the type.
func AnyUse() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "anyuse",
		Doc:  "reports any and interface{} outside a generic constraint and the any boundaries",
		Run: func(pass *analysis.Pass) (any, error) {
			dir := pkgDir(pass)
			if !inAnyScope(dir) || slices.Contains(anyBoundaries(), dir) {
				return nil, nil
			}
			for _, file := range files(pass, true) {
				report(pass, anyFindings(pass, file))
			}
			return nil, nil
		},
	}
}

func anyFindings(pass *analysis.Pass, file *ast.File) []finding {
	allowed := map[ast.Node]bool{}
	allowType := func(fields *ast.FieldList) {
		if fields == nil {
			return
		}
		for _, f := range fields.List {
			allowed[f.Type] = true
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			allowType(n.Type.TypeParams)
			if isScanner(n) {
				allowType(n.Type.Params)
			}
		case *ast.TypeSpec:
			allowType(n.TypeParams)
		}
		return true
	})
	var out []finding
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if n.Name == "any" && !allowed[n] && pass.TypesInfo.Uses[n] == types.Universe.Lookup("any") {
				out = append(out, finding{n.Pos(), "any outside a generic constraint and the any boundaries"})
			}
		case *ast.InterfaceType:
			if len(n.Methods.List) == 0 && !allowed[n] {
				out = append(out, finding{n.Pos(), "interface{} outside a generic constraint and the any boundaries"})
			}
		}
		return true
	})
	return out
}

// inAnyScope reports the directories of internal/ and cmd/.
func inAnyScope(dir string) bool {
	for _, root := range []string{"internal", "cmd"} {
		if dir == root || strings.HasPrefix(dir, root+"/") {
			return true
		}
	}
	return false
}

// isScanner reports a method `Scan(src any) error`, the method of sql.Scanner.
func isScanner(fn *ast.FuncDecl) bool {
	t := fn.Type
	if fn.Recv == nil || fn.Name.Name != "Scan" || t.Params == nil || len(t.Params.List) != 1 || len(t.Params.List[0].Names) > 1 {
		return false
	}
	_, variadic := t.Params.List[0].Type.(*ast.Ellipsis)
	return !variadic && t.Results != nil && len(t.Results.List) == 1 && isIdent(t.Results.List[0].Type, "error")
}
