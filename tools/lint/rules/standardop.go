package rules

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

const (
	apiStoreDir = "internal/store/api"
	standardPkg = modulePath + apiStoreDir + "/standard"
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
// and does not call a function of internal/store/api/standard for it, outside
// standardExceptions. It checks the exported types of `internal/store/api/<entity>` whose name ends
// in Store, and the methods an embedded type of the package gives them. It also reports an
// exception that is no longer needed.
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
	return rel, found && !slices.Contains(sharedAPIStore(), name) && !testSupport(dir)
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
	decls := methodDecls(pass)
	used := map[[2]string]bool{}
	seen := map[*types.Func]bool{}
	for _, fn := range storeMethods(pass.Pkg) {
		decl := decls[fn]
		allowed, standardName := standardCalls()[fn.Name()]
		if seen[fn] || !standardName || decl == nil || callsStandard(pass, decl, allowed) {
			continue
		}
		seen[fn] = true
		key := [2]string{receiverName(fn), fn.Name()}
		if excepted[key] {
			used[key] = true
			continue
		}
		pass.Reportf(decl.Name.Pos(), "%s.%s does not call standard.%s", key[0], key[1], strings.Join(allowed, " or standard."))
	}
	for _, e := range exceptions {
		if e.pkg != pkg {
			continue
		}
		for _, m := range e.methods {
			if !used[[2]string{e.typ, m}] {
				pass.Reportf(files(pass, true)[0].Name.Pos(), "exception %s.%s of standardExceptions is not needed", e.typ, m)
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

// storeMethods returns the methods of the exported types of pkg whose name ends in Store,
// those of embedded types included.
func storeMethods(pkg *types.Package) []*types.Func {
	var out []*types.Func
	for _, name := range pkg.Scope().Names() {
		obj, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok || !obj.Exported() || !strings.HasSuffix(name, "Store") {
			continue
		}
		set := types.NewMethodSet(types.NewPointer(obj.Type()))
		for i := range set.Len() {
			if fn, isFunc := set.At(i).Obj().(*types.Func); isFunc {
				out = append(out, fn.Origin())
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
	found := false
	ast.Inspect(decl, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if fn := typeutil.StaticCallee(pass.TypesInfo, call); fn != nil && fn.Pkg() != nil &&
			fn.Pkg().Path() == standardPkg && slices.Contains(allowed, fn.Name()) {
			found = true
		}
		return !found
	})
	return found
}
