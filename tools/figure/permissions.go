package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"path"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

const (
	statusCandidate = "candidate"
	modulePath      = "github.com/lablup/backend.ai/"
	storeDir        = modulePath + "internal/store/api/"
	pipelinePath    = storeDir + "pipeline"
	apiDir          = modulePath + "internal/api/"
	serviceDir      = modulePath + "internal/service/"
	appDir          = modulePath + "internal/manager/app"
)

// Why an operation has no permission candidate. A call with several reasons has the first of
// this order.
const (
	reasonUnlinked   = "not linked to a store method"
	reasonNoCheck    = "no permission bit is required"
	reasonSuperadmin = "only a superadmin passes"
	reasonMonitor    = "only a superadmin or a monitor passes"
	reasonSelf       = "only the user itself passes"
	reasonNoType     = "the entity type is not a permission type"
	reasonRows       = "the rows or their owners decide the permission"
	reasonSeveral    = "several permission candidates"
	reasonStatic     = "the requirement cannot be read statically"
)

func reasonOrder() []string {
	return []string{reasonUnlinked, reasonNoCheck, reasonSuperadmin, reasonMonitor, reasonSelf, reasonNoType, reasonRows, reasonSeveral, reasonStatic}
}

// The values of requirement.On. It is empty when the sources of a permission do not agree.
const (
	onGlobal = "global"
	onScope  = "scope"
	onTarget = "target"
)

// requirement is a permission with what its bit is required on.
type requirement struct {
	Permission string `json:"permission"`
	On         string `json:"on"`
	// ScopeType is the entity type of the scopes of onScope, empty when the code does not
	// fix it.
	ScopeType string `json:"scope_type"`
}

// mergeRequirements is one requirement for each permission of the lists, sorted. What differs
// between two of one permission is emptied.
func mergeRequirements(lists ...[]requirement) []requirement {
	all := slices.Concat(lists...)
	slices.SortStableFunc(all, func(a, b requirement) int { return strings.Compare(a.Permission, b.Permission) })
	var out []requirement
	for _, r := range all {
		if len(out) == 0 || out[len(out)-1].Permission != r.Permission {
			out = append(out, r)
			continue
		}
		last := &out[len(out)-1]
		if last.On != r.On {
			last.On, last.ScopeType = "", ""
		}
		if last.ScopeType != r.ScopeType {
			last.ScopeType = ""
		}
	}
	return out
}

func permissionNames(reqs []requirement) []string {
	out := make([]string, len(reqs))
	for i, r := range reqs {
		out[i] = r.Permission
	}
	return out
}

// check is what one call of the store asks: the permissions, or why they are unknown.
type check struct {
	reqs   []requirement
	reason string
	// filter is a read that leaves out what is refused and refuses no request.
	filter bool
	// public is a ReadPublic, which a store function also runs to read what its gated call
	// needs (withoutPreparation).
	public bool
	// helper is a call a function of the api package makes for the operation.
	helper bool
}

func unknownCheck(reason string) check { return check{reason: reason} }

// combine is the permissions of all checks, when every one asks the same.
func combine(checks []check) check {
	if len(checks) == 0 {
		return unknownCheck(reasonStatic)
	}
	var reasons []string
	for _, c := range checks {
		if c.reason != "" {
			reasons = append(reasons, c.reason)
		}
	}
	for _, r := range reasonOrder() {
		if slices.Contains(reasons, r) {
			return unknownCheck(r)
		}
	}
	lists := make([][]requirement, len(checks))
	for i, c := range checks {
		if !slices.Equal(permissionNames(c.reqs), permissionNames(checks[0].reqs)) {
			return unknownCheck(reasonSeveral)
		}
		lists[i] = c.reqs
	}
	return check{reqs: mergeRequirements(lists...)}
}

// linker finds the store methods an operation calls and reads what they ask.
type linker struct {
	program
	// roots are the functions of the operations: api, then the operation name in lower case.
	roots map[string]map[string][]*types.Func
	// stores are the types of the stores, a generic one once for each type arguments.
	stores []types.Type
	// wrappers are the structs outside the stores that embed one. The server connects such a
	// struct in place of its store.
	wrappers []types.Type
	cache    map[string]check
	// implemented holds the result of implementors for each interface.
	implemented map[*types.Interface][]types.Type
	// strict is set while the call of a wrapper is read: a References() that cannot be read
	// leaves the operation unknown.
	strict bool
}

// addPermissions reads the Go code of the repository and fills the permissions of the
// operations.
func addPermissions(root string, ops []operation) error {
	l, err := newLinker(&packages.Config{Dir: root}, repositoryPackages())
	if err != nil {
		return err
	}
	for i, op := range ops {
		c := l.operationCheck(op.API, op.Name)
		if c.reason != "" {
			ops[i].Status, ops[i].Reason, ops[i].Permissions = statusUnknown, c.reason, []string{}
			ops[i].Requirements = []requirement{}
			continue
		}
		ops[i].Status, ops[i].Reason, ops[i].Permissions = statusCandidate, "", permissionNames(c.reqs)
		ops[i].Requirements = c.reqs
	}
	return nil
}

// repositoryPackages are the packages the operations are read from.
func repositoryPackages() []string {
	return []string{"./internal/domain/...", "./internal/store/api/...", "./internal/api/...", "./internal/service/...", "./internal/manager/app/..."}
}

func newLinker(cfg *packages.Config, patterns []string) (*linker, error) {
	cfg.Mode = packages.NeedName | packages.NeedFiles | packages.NeedImports | packages.NeedTypes |
		packages.NeedSyntax | packages.NeedTypesInfo
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("load the Go packages: %w", err)
	}
	for _, pkg := range pkgs {
		if len(pkg.Errors) > 0 {
			return nil, fmt.Errorf("load the Go packages: %w", pkg.Errors[0])
		}
	}
	l := &linker{
		program:     newProgram(pkgs),
		roots:       map[string]map[string][]*types.Func{apiGraphQL: {}, apiREST: {}},
		cache:       map[string]check{},
		implemented: map[*types.Interface][]types.Type{},
	}
	seen := map[string]bool{}
	addStore := func(t types.Type) {
		named := namedOf(t)
		if named == nil || named.Obj().Pkg() == nil || !strings.HasPrefix(named.Obj().Pkg().Path(), storeDir) {
			return
		}
		if types.IsInterface(named) || (named.TypeParams().Len() > 0 && named.TypeArgs().Len() == 0) {
			return
		}
		for i := range named.TypeArgs().Len() {
			if _, ok := named.TypeArgs().At(i).(*types.TypeParam); ok {
				return
			}
		}
		if key := types.TypeString(named, nil); !seen[key] {
			seen[key] = true
			l.stores = append(l.stores, named)
		}
	}
	for _, pkg := range pkgs {
		for _, name := range pkg.Types.Scope().Names() {
			if tn, ok := pkg.Types.Scope().Lookup(name).(*types.TypeName); ok && !tn.IsAlias() {
				addStore(tn.Type())
			}
		}
		for _, inst := range pkg.TypesInfo.Instances {
			addStore(inst.Type)
		}
	}
	for _, pkg := range pkgs {
		if strings.HasPrefix(pkg.PkgPath, storeDir) {
			continue
		}
		for _, name := range pkg.Types.Scope().Names() {
			tn, ok := pkg.Types.Scope().Lookup(name).(*types.TypeName)
			if ok && !tn.IsAlias() && slices.ContainsFunc(l.stores, func(s types.Type) bool { return embeds(tn.Type(), s) }) {
				l.wrappers = append(l.wrappers, tn.Type())
			}
		}
	}
	for fn, src := range l.funcs {
		if op, ok := rootOf(fn, src); ok {
			l.roots[op[0]][op[1]] = append(l.roots[op[0]][op[1]], fn)
		}
	}
	return l, nil
}

func operationKey(name string) string { return strings.ToLower(strings.ReplaceAll(name, "_", "")) }

// rootOf reports the operation a function serves, as its API and key: a method of a root resolver of GraphQL, or
// a handler method of a REST tag that takes a request object.
func rootOf(fn *types.Func, src source) (op [2]string, ok bool) {
	recv := fn.Signature().Recv()
	if recv == nil {
		return op, false
	}
	named := namedOf(recv.Type())
	if named == nil {
		return op, false
	}
	switch {
	case src.pkg.PkgPath == modulePath+"internal/api/graphql/resolver":
		switch named.Obj().Name() {
		case "queryResolver", "mutationResolver", "subscriptionResolver":
			return [2]string{apiGraphQL, operationKey(fn.Name())}, true
		}
	case path.Dir(src.pkg.PkgPath) == modulePath+"internal/api/rest":
		params := fn.Signature().Params()
		if params.Len() < 2 {
			return op, false
		}
		if req := namedOf(params.At(1).Type()); req != nil && strings.HasSuffix(req.Obj().Name(), "RequestObject") {
			return [2]string{apiREST, operationKey(fn.Name())}, true
		}
	}
	return op, false
}

// operationCheck is what the store calls of the function of an operation ask.
func (l *linker) operationCheck(api, name string) check {
	fns := l.roots[api][operationKey(name)]
	if len(fns) != 1 {
		return unknownCheck(reasonUnlinked)
	}
	f, ok := l.bind(callee{fn: fns[0]}, nil, 0)
	if !ok {
		return unknownCheck(reasonUnlinked)
	}
	checks := l.apiChecks(f, false, map[*types.Func]bool{fns[0]: true})
	// What a helper reads to build the response filters its rows only.
	kept := slices.DeleteFunc(slices.Clone(checks), func(c check) bool { return c.helper && c.filter })
	if len(kept) > 0 {
		checks = kept
	}
	if len(checks) == 0 {
		return unknownCheck(reasonUnlinked)
	}
	return combine(checks)
}

// apiChecks are the checks of the store methods a function of the api layer calls or passes
// on, itself or through the functions of the api, service and app packages.
func (l *linker) apiChecks(f *frame, helper bool, seen map[*types.Func]bool) []check {
	var out []check
	follow := func(c callee) {
		if c.fn.Pkg() == nil || !isFollowed(c.fn.Pkg().Path()) || seen[c.fn.Origin()] {
			return
		}
		seen[c.fn.Origin()] = true
		if g, ok := l.bind(c, nil, 0); ok {
			out = append(out, l.apiChecks(g, true, seen)...)
		}
	}
	ast.Inspect(f.decl.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			if fn, ok := f.pkg.TypesInfo.Uses[x].(*types.Func); ok && fn.Signature().Recv() == nil {
				follow(callee{fn: fn})
			}
		case *ast.SelectorExpr:
			sel, ok := f.pkg.TypesInfo.Selections[x]
			if !ok || sel.Kind() != types.MethodVal {
				return true
			}
			fn, ok := sel.Obj().(*types.Func)
			if !ok {
				return true
			}
			recv := f.subst(sel.Recv())
			c, isStore := l.storeCheck(recv, fn)
			switch {
			case isStore:
				c.helper = helper
				out = append(out, c)
			case !types.IsInterface(recv):
				follow(callee{fn: fn, recv: &value{typ: recv}})
			}
		}
		return true
	})
	return out
}

// isFollowed reports a package whose functions are read for the store calls they make.
func isFollowed(p string) bool {
	return strings.HasPrefix(p, apiDir) || strings.HasPrefix(p, serviceDir) || p == appDir
}

// embeds reports a struct t with an embedded field of the type of s.
func embeds(t, s types.Type) bool {
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := range st.NumFields() {
		if !st.Field(i).Embedded() {
			continue
		}
		// Two types are identical only when they have one origin, which is cheaper to compare.
		named, of := namedOf(st.Field(i).Type()), namedOf(s)
		if named != nil && of != nil && named.Origin() == of.Origin() && types.Identical(named, s) {
			return true
		}
	}
	return false
}

// implementors are the stores and wrappers that implement iface. A store that one of the
// wrappers embeds is left out: the wrapper stands in its place.
func (l *linker) implementors(iface *types.Interface) []types.Type {
	if found, ok := l.implemented[iface]; ok {
		return found
	}
	var found []types.Type
	for _, s := range slices.Concat(l.stores, l.wrappers) {
		if types.Implements(types.NewPointer(s), iface) {
			found = append(found, s)
		}
	}
	all := slices.Clone(found)
	found = slices.DeleteFunc(found, func(s types.Type) bool {
		return slices.ContainsFunc(all, func(w types.Type) bool { return embeds(w, s) })
	})
	l.implemented[iface] = found
	return found
}

// isOps reports an interface a store may be called through: a capability, or one that a
// package of the api or service layer declares.
func isOps(t types.Type) bool {
	named := namedOf(t)
	if named == nil || named.Obj().Pkg() == nil {
		return false
	}
	p := named.Obj().Pkg().Path()
	return p == modulePath+"internal/domain/capability" ||
		(strings.HasPrefix(p, apiDir) && path.Base(p) != "gen") || strings.HasPrefix(p, serviceDir)
}

// storeCheck reads the check of a method called on recv. It reports false for a call that is
// none of a store.
func (l *linker) storeCheck(recv types.Type, fn *types.Func) (check, bool) {
	var target types.Type
	if iface, ok := recv.Underlying().(*types.Interface); ok {
		if !isOps(recv) {
			return check{}, false
		}
		found := l.implementors(iface)
		// A service also declares interfaces that no store implements.
		if len(found) == 0 && strings.HasPrefix(namedOf(recv).Obj().Pkg().Path(), serviceDir) {
			return check{}, false
		}
		if len(found) != 1 {
			return unknownCheck(reasonUnlinked), true
		}
		target = types.NewPointer(found[0])
	} else {
		named := namedOf(recv)
		if named == nil || named.Obj().Pkg() == nil || !strings.HasPrefix(named.Obj().Pkg().Path(), storeDir) {
			return check{}, false
		}
		target = recv
	}
	outer := l.strict
	defer func() { l.strict = outer }()
	l.strict = outer || slices.ContainsFunc(l.wrappers, func(w types.Type) bool { return types.Identical(w, namedOf(target)) })
	key := fmt.Sprintf("%s.%s %t", types.TypeString(target, nil), fn.Name(), l.strict)
	if c, ok := l.cache[key]; ok {
		return c, true
	}
	c := unknownCheck(reasonUnlinked)
	l.cache[key] = c // ends a self reference
	if m, ok := l.method(&value{typ: target}, fn.Name(), fn.Pkg()); ok {
		if f, ok := l.bind(m, nil, 0); ok {
			var checks []check
			seen := map[*types.Func]bool{m.fn.Origin(): true}
			// A method of a wrapper is read as the api layer is: for the store calls it makes.
			ofStore := strings.HasPrefix(m.fn.Pkg().Path(), storeDir)
			if ofStore {
				checks = withoutPreparation(l.pipelineChecks(f, seen))
			} else {
				checks = l.apiChecks(f, false, seen)
			}
			if ofStore || len(checks) > 0 {
				c = combine(checks)
				c.filter = len(checks) > 0 && !slices.ContainsFunc(checks, func(k check) bool { return !k.filter })
			}
		}
	}
	l.cache[key] = c
	return c, true
}

// withoutPreparation drops the public reads of a store function that also has a call a
// permission is decided for: they read what that call needs, such as the scope of its
// requirement. A function of calls with no permission only keeps them.
func withoutPreparation(checks []check) []check {
	if !slices.ContainsFunc(checks, func(c check) bool { return c.reason != reasonNoCheck }) {
		return checks
	}
	return slices.DeleteFunc(checks, func(c check) bool { return c.public })
}

// pipelineChecks are the checks of the pipeline calls of a store function and of the store
// functions it calls. A method of an interface is not followed.
func (l *linker) pipelineChecks(f *frame, seen map[*types.Func]bool) []check {
	var out []check
	ast.Inspect(f.decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		c, ok := l.callOf(f, call)
		if !ok || c.fn.Pkg() == nil || !strings.HasPrefix(c.fn.Pkg().Path(), storeDir) {
			return true
		}
		args := make([]*value, len(call.Args))
		for i, a := range call.Args {
			args[i] = l.eval(f, a)
		}
		if c.fn.Pkg().Path() == pipelinePath {
			if got, ok := l.entryCheck(f, c.fn.Name(), args); ok {
				out = append(out, got)
				return true
			}
		}
		if seen[c.fn.Origin()] {
			return true
		}
		if g, ok := l.bind(c, args, f.depth+1); ok {
			seen[c.fn.Origin()] = true
			out = append(out, l.pipelineChecks(g, seen)...)
			delete(seen, c.fn.Origin())
		}
		return true
	})
	return out
}

// entryCheck is the check of a call of an operation of the pipeline. It reports false for
// another function of the package.
func (l *linker) entryCheck(f *frame, name string, args []*value) (check, bool) {
	var c check
	switch name {
	case "Write", "Read", "ReadStream", "WriteBulk", "ReadBulk", "ReadScopeEach":
		c = l.requirementCheck(f, args[2])
		c.filter = name == "ReadBulk" || name == "ReadScopeEach"
	case "ReadNested", "ReadNestedSessions", "ReadNestedReadable", "ReadReadable":
		c = unknownCheck(reasonRows)
		c.filter = true
	case "Authorize":
		// With Candidates a refused requirement does not refuse the request: the rows decide.
		if _, narrowed := l.method(args[2], "Candidates", nil); narrowed {
			c = unknownCheck(reasonRows)
			c.filter = true
		} else {
			// Authorize reads no References.
			c = l.ofRequirement(f, args[2], l.invoke(f, args[2], "Requirement"))
		}
	case "Join", "Leave":
		c = l.opCheck(l.invoke(f, args[2], "Membership"), nil)
	case "ReadPublic":
		c = unknownCheck(reasonNoCheck)
		c.public = true
	case "ReadPublicSearch", "ReadSignedIn", "ReadSignedInBulk", "WriteAsLogin", "WriteAsWorker":
		c = unknownCheck(reasonNoCheck)
	default:
		return check{}, false
	}
	return c, true
}

// invoke runs a method of v with arguments of the declared types. It is nil for no method.
func (l *linker) invoke(f *frame, v *value, name string) *value {
	c, ok := l.method(v, name, nil)
	if !ok {
		if named := namedOf(v.typ); named != nil {
			c, ok = l.method(v, name, named.Obj().Pkg())
		}
	}
	if !ok {
		return nil
	}
	return l.run(c, nil, f.depth+1)
}

// requirementCheck is the check of a Writer or Reader: its Requirement, the References every
// request has and its AlwaysReferenced. A store method called directly keeps its candidate
// without the References() that cannot be read statically.
func (l *linker) requirementCheck(f *frame, w *value) check {
	c := l.ofRequirement(f, w, l.invoke(f, w, "Requirement"))
	if c.reason != "" {
		return c
	}
	refs, read := l.fixedReferences(f, w)
	if !read && l.strict {
		return unknownCheck(reasonStatic)
	}
	for _, ref := range refs {
		got := l.ofRequirement(f, w, ref)
		if got.reason != "" {
			return got
		}
		c.reqs = mergeRequirements(c.reqs, got.reqs)
	}
	ops, read := l.alwaysReferenced(f, w)
	if !read {
		return unknownCheck(reasonStatic)
	}
	for _, op := range ops {
		got := l.opCheck(&value{fields: map[string]*value{"Op": op}}, nil)
		if got.reason != "" {
			return got
		}
		// Each is asked on the one entity referred to.
		for i := range got.reqs {
			got.reqs[i].On = onTarget
		}
		c.reqs = mergeRequirements(c.reqs, got.reqs)
	}
	return c
}

// alwaysReferenced are the operations of the AlwaysReferenced method of w: those every request
// is asked on an entity it refers to, where References() and the body cannot tell that
// statically. It reports false for a method whose body is not one return of a slice literal.
func (l *linker) alwaysReferenced(f *frame, w *value) ([]*value, bool) {
	m, ok := l.method(w, "AlwaysReferenced", nil)
	if !ok {
		return nil, true
	}
	g, ok := l.bind(m, nil, f.depth+1)
	if !ok || len(g.decl.Body.List) != 1 {
		return nil, false
	}
	return l.returnedSlice(g, g.decl.Body.List[0])
}

// fixedReferences are the References every request has: those of a body that is one return of
// a slice literal. It reports false when that cannot be told: the body is read only when it is
// one return of a slice literal or nil, or ifs that each return one before a last return. The
// references behind such an if depend on the input and are left out.
func (l *linker) fixedReferences(f *frame, w *value) ([]*value, bool) {
	m, ok := l.method(w, "References", nil)
	if !ok {
		return nil, true
	}
	g, ok := l.bind(m, nil, f.depth+1)
	if !ok || len(g.decl.Body.List) == 0 {
		return nil, false
	}
	last := len(g.decl.Body.List) - 1
	for _, stmt := range g.decl.Body.List[:last] {
		s, ok := stmt.(*ast.IfStmt)
		if !ok || s.Else != nil || len(s.Body.List) != 1 {
			return nil, false
		}
		if _, ok := l.returnedSlice(g, s.Body.List[0]); !ok {
			return nil, false
		}
	}
	items, ok := l.returnedSlice(g, g.decl.Body.List[last])
	if last > 0 {
		items = nil
	}
	return items, ok
}

// returnedSlice are the items of a statement that returns nil or a slice literal.
func (l *linker) returnedSlice(f *frame, stmt ast.Stmt) ([]*value, bool) {
	ret, ok := stmt.(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil, false
	}
	if f.pkg.TypesInfo.Types[ret.Results[0]].IsNil() {
		return nil, true
	}
	lit, ok := ret.Results[0].(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	return l.literal(f, lit).items, true
}

// ofRequirement is the check of a rbac requirement of w.
func (l *linker) ofRequirement(f *frame, w, req *value) check {
	switch {
	case req == nil:
		return unknownCheck(reasonStatic)
	case req.many:
		return unknownCheck(reasonSeveral)
	}
	named := namedOf(req.typ)
	if named == nil || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != modulePath+"internal/domain/rbac" {
		return unknownCheck(reasonStatic)
	}
	switch named.Obj().Name() {
	case "SingleRequirement":
		return l.opCheck(req, []*value{req.fields["ID"]})
	case "RelationRequirement":
		ends := req.fields["Ends"]
		if ends == nil || !ends.list || len(ends.items) == 0 {
			return unknownCheck(reasonStatic)
		}
		return l.opCheck(req, ends.items)
	case "GlobalRequirement":
		return l.opCheck(req, nil)
	case "ScopeRequirement", "ScopeEachRequirement":
		return l.opCheck(req, nil)
	case "BulkRequirement":
		return l.bulkCheck(f, w, req)
	case "SuperadminRequirement":
		return unknownCheck(reasonSuperadmin)
	case "MonitorReadRequirement":
		return unknownCheck(reasonMonitor)
	case "AnyOfRequirement":
		return unknownCheck(reasonSeveral)
	case "FieldRequirement", "FieldOwnerRequirement", "FieldOwnerCandidatesRequirement", "NestedRequirement":
		return unknownCheck(reasonRows)
	}
	return unknownCheck(reasonStatic)
}

// bulkCheck takes the entity types from the Targets of an item.
func (l *linker) bulkCheck(f *frame, w, req *value) check {
	if kind, ok := req.fields["Kind"]; ok && !kind.zero {
		n, exact := constant.Int64Val(constant.ToInt(kind.con))
		if kind.con == nil || !exact {
			return unknownCheck(reasonStatic)
		}
		if rbac.BulkKind(n) == rbac.BulkFieldOwners {
			return unknownCheck(reasonRows)
		}
	}
	targets := l.invoke(f, w, "Targets")
	if targets == nil || !targets.list || len(targets.items) == 0 {
		return unknownCheck(reasonStatic)
	}
	return l.opCheck(req, targets.items)
}

// opCheck is the bits of the operation of req. With ids, the entity type of each is that of
// the id, as the gate decides it (rbac/queries.sql); without, that of the operation.
func (l *linker) opCheck(req *value, ids []*value) check {
	if req == nil {
		return unknownCheck(reasonStatic)
	}
	op := req.fields["Op"]
	if op == nil || op.fields["Operation"] == nil {
		return unknownCheck(reasonStatic)
	}
	operation := op.fields["Operation"]
	bits, ok := intOf(operation.fields["Permission"])
	if !ok || bits == 0 {
		return unknownCheck(reasonStatic)
	}
	if self, ok := operation.fields["SelfOnly"]; ok && !self.zero {
		if self.con == nil {
			return unknownCheck(reasonStatic)
		}
		if constant.BoolVal(self.con) {
			return unknownCheck(reasonSelf)
		}
	}
	var entities []string
	if ids == nil {
		name, ok := stringOf(operation.fields["EntityType"])
		if !ok {
			return unknownCheck(reasonStatic)
		}
		entities = []string{name}
	}
	for _, id := range ids {
		if id == nil {
			return unknownCheck(reasonStatic)
		}
		name, ok := stringOf(id.fields["Type"])
		if !ok {
			return unknownCheck(reasonStatic)
		}
		entities = append(entities, name)
	}
	on, scopeType := l.requiredOn(req)
	var reqs []requirement
	for _, name := range entities {
		if !permission.Known(name) {
			return unknownCheck(reasonNoType)
		}
		for _, b := range permission.Bits() {
			if rbac.Permission(bits)&b != 0 {
				reqs = append(reqs, requirement{Permission: name + ":" + bitName(b), On: on, ScopeType: scopeType})
			}
		}
	}
	return check{reqs: mergeRequirements(reqs)}
}

// requiredOn is what a requirement needs its bit on, and the entity type of the scopes.
func (l *linker) requiredOn(req *value) (on, scopeType string) {
	named := namedOf(req.typ)
	if named == nil {
		return "", ""
	}
	switch named.Obj().Name() {
	case "GlobalRequirement":
		return onGlobal, ""
	case "SingleRequirement", "RelationRequirement", "BulkRequirement":
		return onTarget, ""
	case "ScopeRequirement", "ScopeEachRequirement":
		scopes := req.fields["Scopes"]
		if scopes == nil || !scopes.list || len(scopes.items) == 0 {
			return onScope, ""
		}
		for i, item := range scopes.items {
			name, ok := "", false
			if item != nil {
				name, ok = stringOf(item.fields["Type"])
			}
			if !ok || (i > 0 && name != scopeType) {
				return onScope, ""
			}
			scopeType = name
		}
		return onScope, scopeType
	case "MembershipRequirement":
		// The scope is the project, a typed id rather than a RuntimeID.
		if id := req.fields["Project"]; id != nil {
			if v, ok := l.runtimeID(&frame{}, id, id.typ); ok {
				scopeType, _ = stringOf(v.fields["Type"])
			}
		}
		return onScope, scopeType
	}
	return "", ""
}

func intOf(v *value) (int64, bool) {
	if v == nil || v.con == nil {
		return 0, false
	}
	return constant.Int64Val(constant.ToInt(v.con))
}

func stringOf(v *value) (string, bool) {
	if v == nil || v.con == nil || v.con.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(v.con), true
}

// bitName is the name of a bit in the role preset seeds.
func bitName(b rbac.Permission) string {
	switch b {
	case rbac.PermissionRead:
		return "read"
	case rbac.PermissionUpdate:
		return "update"
	case rbac.PermissionCreate:
		return "create"
	case rbac.PermissionSoftDelete:
		return "soft_delete"
	case rbac.PermissionHardDelete:
		return "hard_delete"
	case rbac.PermissionNone:
		return ""
	}
	return ""
}
