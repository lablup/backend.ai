package rules

import (
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

const (
	apiStoreDir = "internal/store/api"
	standardPkg = modulePath + apiStoreDir + "/standard"
	pipelinePkg = modulePath + apiStoreDir + "/pipeline"
)

// standardCalls maps each method name of a standard operation to the functions of
// internal/store/api/standard that run it.
func standardCalls() map[string][]string {
	return map[string][]string{
		"Get":                   {"Get", "SignedInGet"},
		"BulkGet":               {"BulkGet", "SignedInBulkGet"},
		"Update":                {"Update"},
		"SoftDelete":            {"SoftDelete"},
		"Restore":               {"Restore"},
		"Purge":                 {"Purge", "PurgeNow"},
		"PartialBulkUpdate":     {"PartialBulkUpdate"},
		"PartialBulkSoftDelete": {"PartialBulkSoftDelete"},
		"PartialBulkRestore":    {"PartialBulkRestore"},
		"PartialBulkPurge":      {"PartialBulkPurge", "PartialBulkPurgeNow"},
		"GlobalSearch":          {"GlobalSearch"},
		"GlobalExport":          {"GlobalExport"},
	}
}

// standardException is the methods of one type that do not call internal/store/api/standard
// for one reason. pkg is relative to internal/store/api.
type standardException struct {
	pkg     string
	typ     string
	methods []string
	reason  string
}

// StandardOperation reports a method of an entity store that has the name of a standard operation
// and does not call a function of internal/store/api/standard for it, or calls it beside an
// operation of pipeline or another standard operation of the store, outside standardExceptions.
// It checks the exported types of `internal/store/api/<entity>` whose name ends in Store, the
// methods embedded types give them included. It also reports an entity store package with no such
// type, such a method of a type of another package and an exception that is no longer needed.
func StandardOperation() *analysis.Analyzer {
	return standardOperation(standardExceptions())
}

func standardOperation(exceptions []standardException) *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "standardop",
		Doc:  "reports a standard operation of an entity store that does not call the standard package",
		Run: func(pass *analysis.Pass) (any, error) {
			pkg, ok := entityStorePkg(pkgDir(pass))
			if !ok || strings.HasSuffix(pass.Pkg.Name(), "_test") {
				return nil, nil
			}
			checkStandard(pass, pkg, exceptions)
			return nil, nil
		},
	}
}

// entityStorePkg returns the directory of an entity store relative to internal/store/api.
// The shared packages and the test-support packages are not entity stores.
func entityStorePkg(dir string) (string, bool) {
	rel, found := strings.CutPrefix(dir, apiStoreDir+"/")
	name, _, _ := strings.Cut(rel, "/")
	return rel, found && !slices.Contains(sharedAPIStore(), name) && !testSupport(rel)
}

// sharedAPIStore lists the subdirectories of internal/store/api that are not entity stores. It is
// the `shared` of that group of `siblingimport` in .golangci.yml.
func sharedAPIStore() []string {
	return []string{"pipeline", "standard", "search", "rbac", "audit", "writepos"}
}

// testSupport reports whether rel, a directory relative to internal/store/api, is a test-support
// package of an entity: a subpackage whose last element is `<entity>test` or `<entity>storetest`.
func testSupport(rel string) bool {
	entity, sub, found := strings.Cut(rel, "/")
	last := path.Base(sub)
	return found && (last == entity+"test" || last == entity+"storetest")
}

func checkStandard(pass *analysis.Pass, pkg string, exceptions []standardException) {
	excepted := map[[2]string]bool{}
	for _, e := range exceptions {
		if e.pkg == pkg {
			for _, m := range e.methods {
				excepted[[2]string{e.typ, m}] = true
			}
		}
	}
	sources := files(pass, true)
	if len(sources) == 0 {
		return
	}
	methods := storeMethods(pass.Pkg)
	if len(methods.stores) == 0 {
		pass.Reportf(sources[0].Name.Pos(), "entity store package with no exported *Store type")
	}
	decls := methodDecls(pass)
	used := map[[2]string]bool{}
	seen := map[*types.Func]bool{}
	for _, m := range methods.methods {
		allowed, standardName := standardCalls()[m.fn.Name()]
		if !standardName || seen[m.fn] {
			continue
		}
		seen[m.fn] = true
		key := [2]string{receiverName(m.fn), m.fn.Name()}
		var pos token.Pos
		var msg string
		switch decl := decls[m.fn]; {
		case m.fn.Pkg() != pass.Pkg:
			key[0] = m.store.Name()
			pos, msg = m.store.Pos(), "comes from a type of another package"
		case decl == nil:
			continue
		case !callsStandard(pass, decl, allowed):
			pos, msg = decl.Name.Pos(), "does not call standard."+strings.Join(allowed, " or standard.")
		case callsOwnOperation(pass, decl, methods):
			pos, msg = decl.Name.Pos(), "calls standard beside its own operation"
		default:
			continue
		}
		if excepted[key] {
			used[key] = true
			continue
		}
		pass.Reportf(pos, "%s.%s %s", key[0], key[1], msg)
	}
	for _, e := range exceptions {
		if e.pkg != pkg {
			continue
		}
		for _, m := range e.methods {
			if !used[[2]string{e.typ, m}] {
				pass.Reportf(sources[0].Name.Pos(), "exception %s.%s of standardExceptions is not needed", e.typ, m)
			}
		}
	}
}

// methodDecls returns the declarations of the methods in the files that are not tests.
func methodDecls(pass *analysis.Pass) map[*types.Func]*ast.FuncDecl {
	out := map[*types.Func]*ast.FuncDecl{}
	for _, file := range files(pass, true) {
		for _, d := range file.Decls {
			decl, ok := d.(*ast.FuncDecl)
			if !ok || decl.Recv == nil {
				continue
			}
			if fn, isFunc := pass.TypesInfo.Defs[decl.Name].(*types.Func); isFunc {
				out[fn] = decl
			}
		}
	}
	return out
}

type storeMethod struct {
	store *types.TypeName
	fn    *types.Func
}

type storeSet struct {
	stores  []*types.TypeName
	methods []storeMethod
}

// storeMethods returns the exported types of pkg whose name ends in Store and their methods,
// those of embedded types included.
func storeMethods(pkg *types.Package) storeSet {
	var out storeSet
	for _, name := range pkg.Scope().Names() {
		obj, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok || !obj.Exported() || !strings.HasSuffix(name, "Store") {
			continue
		}
		out.stores = append(out.stores, obj)
		set := types.NewMethodSet(types.NewPointer(obj.Type()))
		for i := range set.Len() {
			if fn, isFunc := set.At(i).Obj().(*types.Func); isFunc {
				out.methods = append(out.methods, storeMethod{store: obj, fn: fn.Origin()})
			}
		}
	}
	return out
}

func receiverName(fn *types.Func) string {
	t := fn.Signature().Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := t.(*types.Named); ok {
		return n.Obj().Name()
	}
	return ""
}

// callsStandard reports whether the body calls one of the allowed functions of the standard
// package.
func callsStandard(pass *analysis.Pass, decl *ast.FuncDecl, allowed []string) bool {
	return calls(pass, decl, func(fn *types.Func) bool {
		return fn.Pkg().Path() == standardPkg && slices.Contains(allowed, fn.Name())
	})
}

// callsOwnOperation reports whether the body calls an operation of pipeline or another method of
// a store that has the name of a standard operation.
func callsOwnOperation(pass *analysis.Pass, decl *ast.FuncDecl, methods storeSet) bool {
	return calls(pass, decl, func(fn *types.Func) bool {
		if fn.Signature().Recv() == nil {
			return fn.Pkg().Path() == pipelinePkg && isPipelineOperation(fn.Name())
		}
		_, standardName := standardCalls()[fn.Name()]
		return standardName && fn.Origin() != pass.TypesInfo.Defs[decl.Name] &&
			slices.ContainsFunc(methods.methods, func(m storeMethod) bool { return m.fn == fn.Origin() })
	})
}

func isPipelineOperation(name string) bool {
	return slices.ContainsFunc([]string{"Read", "Write", "Join", "Leave"}, func(prefix string) bool {
		return strings.HasPrefix(name, prefix)
	})
}

// calls reports whether the body calls a function that match accepts.
func calls(pass *analysis.Pass, decl *ast.FuncDecl, match func(*types.Func) bool) bool {
	found := false
	ast.Inspect(decl, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if fn := typeutil.StaticCallee(pass.TypesInfo, call); fn != nil && fn.Pkg() != nil && match(fn) {
			found = true
		}
		return !found
	})
	return found
}
