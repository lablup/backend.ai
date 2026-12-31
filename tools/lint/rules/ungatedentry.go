package rules

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// ungatedCaller is the functions of one type that may use one entry for one reason. pkg is
// relative to internal/store/api and typ is empty for a function with no receiver. entry is
// `pipeline.<Name>`, `standard.<Name>` or the name of a forwarding function of the same package.
type ungatedCaller struct {
	pkg     string
	typ     string
	methods []string
	entry   string
	// forwards marks a function that gives the body it receives to the entry: its own uses need
	// an item too.
	forwards bool
	reason   string
}

// ungatedUse is one caller and the entry it uses.
type ungatedUse struct {
	caller string
	entry  string
}

// ungatedEntries are the functions that run a store operation with no single permission decision.
func ungatedEntries() map[string][]string {
	return map[string][]string{
		pipelinePkg: {"WriteAsWorker", "WriteAsLogin", "ReadSignedIn", "ReadSignedInBulk", "ReadPublic", "ReadPublicSearch", "ReadReadable"},
		standardPkg: {"SignedInGet", "SignedInBulkGet", "SignedInSearch"},
	}
}

// UngatedEntry reports a function that uses an entry of ungatedEntries, by a call or as a value,
// and is not in ungatedCallers, and an item of the list that is no longer used. The pipeline
// package and the signed-in functions of the standard package are the entries themselves.
// It also reports a listed function that takes a body and is not marked as forwarding it; a body
// kept in a struct field is not found.
func UngatedEntry() *analysis.Analyzer {
	return ungatedEntry(ungatedCallers())
}

func ungatedEntry(callers []ungatedCaller) *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "ungatedentry",
		Doc:  "reports a use of a store entry with no single permission decision outside the list",
		Run: func(pass *analysis.Pass) (any, error) {
			if pass.Pkg.Path() != pipelinePkg && !strings.HasSuffix(pass.Pkg.Name(), "_test") {
				checkUngated(pass, callers)
			}
			return nil, nil
		},
	}
}

func checkUngated(pass *analysis.Pass, callers []ungatedCaller) {
	sources := files(pass, true)
	if len(sources) == 0 {
		return
	}
	pkg := strings.TrimPrefix(pkgDir(pass), apiStoreDir+"/")
	allowed := map[ungatedUse]bool{}
	forwarders := map[string]bool{}
	var listed []ungatedUse
	for _, c := range callers {
		if c.pkg != pkg {
			continue
		}
		for _, m := range c.methods {
			use := ungatedUse{caller: qualified(c.typ, m), entry: c.entry}
			allowed[use] = true
			listed = append(listed, use)
			if c.forwards {
				forwarders[use.caller] = true
			}
		}
	}
	used := map[ungatedUse]bool{}
	callerNames := map[string]bool{}
	for _, use := range listed {
		callerNames[use.caller] = true
	}
	for _, file := range sources {
		for _, decl := range file.Decls {
			caller := declName(pass, decl)
			if pass.Pkg.Path() == standardPkg && slices.Contains(ungatedEntries()[standardPkg], caller) {
				continue
			}
			if callerNames[caller] && !forwarders[caller] && takesBody(pass, decl) {
				pass.Reportf(decl.Pos(), "%s of ungatedCallers takes the body of an entry, so its items need forwards", caller)
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				entry, ok := entryName(pass, pass.TypesInfo.Uses[id], forwarders)
				if !ok {
					return true
				}
				use := ungatedUse{caller: caller, entry: entry}
				if allowed[use] {
					used[use] = true
				} else {
					pass.Reportf(id.Pos(), "%s uses %s, which makes no single permission decision, and is not in ungatedCallers", caller, entry)
				}
				return true
			})
		}
	}
	for _, use := range listed {
		if !used[use] {
			pass.Reportf(sources[0].Name.Pos(), "%s of ungatedCallers no longer uses %s", use.caller, use.entry)
		}
	}
}

// takesBody reports whether a parameter of the function is the body of an entry.
func takesBody(pass *analysis.Pass, decl ast.Decl) bool {
	d, ok := decl.(*ast.FuncDecl)
	if !ok {
		return false
	}
	fn, ok := pass.TypesInfo.Defs[d.Name].(*types.Func)
	if !ok {
		return false
	}
	params := fn.Signature().Params()
	for i := range params.Len() {
		if isBody(params.At(i).Type()) {
			return true
		}
	}
	return false
}

// isBody reports whether t is a body type of pipeline, a pointer to one or a type parameter
// constrained by one.
func isBody(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.Pointer:
		return isBody(t.Elem())
	case *types.TypeParam:
		return isBody(t.Constraint())
	case *types.Interface:
		for i := range t.NumEmbeddeds() {
			if isBody(t.EmbeddedType(i)) {
				return true
			}
		}
	case *types.Named:
		obj := t.Obj()
		return obj.Pkg() != nil && obj.Pkg().Path() == pipelinePkg && slices.Contains(bodyTypes(), obj.Name())
	}
	return false
}

// bodyTypes are the types of pipeline that an entry of ungatedEntries takes as its body.
func bodyTypes() []string {
	return []string{"PublicReader", "PublicSearch", "WorkerWriter", "LoginWriter", "SignedInReader", "SignedInBulkReader", "ReadableReader"}
}

// entryName returns the name of the entry obj is: an entry of ungatedEntries, or a forwarding
// function of the package.
func entryName(pass *analysis.Pass, obj types.Object, forwarders map[string]bool) (string, bool) {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Pkg() == nil {
		return "", false
	}
	fn = fn.Origin()
	if fn.Signature().Recv() == nil && slices.Contains(ungatedEntries()[fn.Pkg().Path()], fn.Name()) {
		return fn.Pkg().Name() + "." + fn.Name(), true
	}
	if fn.Pkg() != pass.Pkg {
		return "", false
	}
	name := fn.Name()
	if fn.Signature().Recv() != nil {
		name = qualified(receiverName(fn), name)
	}
	return name, forwarders[name]
}

// declName returns the name of the function a use is in: `Type.method`, `function`, or the
// declaration outside every function.
func declName(pass *analysis.Pass, decl ast.Decl) string {
	d, ok := decl.(*ast.FuncDecl)
	if !ok {
		return "a package-level declaration"
	}
	fn, ok := pass.TypesInfo.Defs[d.Name].(*types.Func)
	if !ok || fn.Signature().Recv() == nil {
		return d.Name.Name
	}
	return qualified(receiverName(fn), fn.Name())
}

func qualified(typ, name string) string {
	if typ == "" {
		return name
	}
	return typ + "." + name
}
