package rules

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/analysis"
)

const storeRoot = "internal/store/postgres/"

// StoreQuery checks the sqlc query a store calls against its name. In an entity store
// (`service/<entity>`, `reconcile/<entity>`) the query is one of the names of the entity
// vocabulary. In every other store the query name is the name of the function that calls it
// with the first letter in upper case. The `graph` store, test files and generated files are
// not checked.
func StoreQuery() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "storequery",
		Doc:  "reports a store query whose name does not follow the store rule",
		Run: func(pass *analysis.Pass) (any, error) {
			dir := pkgDir(pass)
			if !strings.HasPrefix(dir, storeRoot) || skipsStoreQuery(dir) {
				return nil, nil
			}
			entity, isEntity := entityOf(dir + "/x")
			for _, file := range files(pass, true) {
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						query, ok := sqlgenQuery(pass, call)
						if !ok {
							return true
						}
						if isEntity {
							if allowed := entityQueries(entity.name); !slices.Contains(allowed, query) {
								pass.Reportf(call.Pos(), "query %s is not one of %s", query, strings.Join(allowed, ", "))
							}
						} else if want := upperFirst(fn.Name.Name); query != want {
							pass.Reportf(call.Pos(), "query %s is called by %s; name it %s", query, fn.Name.Name, want)
						}
						return true
					})
				}
			}
			return nil, nil
		},
	}
}

// skipsStoreQuery reports the directories no query name is checked in: the `graph` store and
// the generated package of a store.
func skipsStoreQuery(dir string) bool {
	graph := storeRoot + "graph"
	return dir == graph || strings.HasPrefix(dir, graph+"/") || strings.HasSuffix(dir, "/internal/sqlgen")
}

// sqlgenQuery returns the name of the query a call runs: the method of `*Queries` of a
// generated `internal/sqlgen` package.
func sqlgenQuery(pass *analysis.Pass, call *ast.CallExpr) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	selection := pass.TypesInfo.Selections[sel]
	if selection == nil || selection.Kind() != types.MethodVal {
		return "", false
	}
	recv := selection.Recv()
	if ptr, isPtr := recv.(*types.Pointer); isPtr {
		recv = ptr.Elem()
	}
	named, ok := recv.(*types.Named)
	if !ok || named.Obj().Name() != "Queries" || named.Obj().Pkg() == nil {
		return "", false
	}
	if !strings.HasSuffix(named.Obj().Pkg().Path(), "/internal/sqlgen") {
		return "", false
	}
	return sel.Sel.Name, true
}

// entityQueries lists the query names of an entity store.
func entityQueries(entity string) []string {
	var name strings.Builder
	for _, word := range strings.Split(entity, "_") {
		name.WriteString(upperFirst(word))
	}
	e := name.String()
	return []string{"Create" + e, "Get" + e, "Lookup" + e, "Update" + e, "Lock" + e + "DesiredState", "Set" + e + "DesiredState"}
}

func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}
