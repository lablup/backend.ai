package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// value is what the evaluator knows of an expression: its type, and when the code fixes them,
// its constant, the fields of a composite literal or the items of a slice literal. A value
// with only a type is not read further than its type.
type value struct {
	typ    types.Type
	con    constant.Value
	fields map[string]*value
	items  []*value
	list   bool // items are those of a slice literal
	many   bool // the returns of a function give different values
	zero   bool // the zero value: nil, or a field a composite literal leaves out
}

// key is the same for two values the evaluator cannot tell apart.
func (v *value) key() string {
	if v == nil {
		return "nil"
	}
	out := fmt.Sprintf("%s|%v|%v|%v|%v", types.TypeString(v.typ, nil), v.con, v.list, v.many, v.zero)
	names := make([]string, 0, len(v.fields))
	for name := range v.fields {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		// The names of an operation do not change what it asks.
		if name == "ActionName" || name == "CodeOperation" {
			continue
		}
		out += "{" + name + ":" + v.fields[name].key() + "}"
	}
	for _, item := range v.items {
		out += "[" + item.key() + "]"
	}
	return out
}

// source is one function declaration and the package it is in.
type source struct {
	decl *ast.FuncDecl
	pkg  *packages.Package
}

// program is the functions of the loaded packages.
type program struct {
	funcs map[*types.Func]source
}

func newProgram(pkgs []*packages.Package) program {
	p := program{funcs: map[*types.Func]source{}}
	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				if obj, ok := pkg.TypesInfo.Defs[fn.Name].(*types.Func); ok {
					p.funcs[obj] = source{decl: fn, pkg: pkg}
				}
			}
		}
	}
	return p
}

// maxDepth bounds the calls the evaluator follows inside one expression.
const maxDepth = 12

// frame is one function being evaluated: its arguments and the types of its type parameters.
type frame struct {
	source
	vars    map[types.Object]*value
	tparams map[*types.TypeParam]types.Type
	depth   int
}

// callee is a function to run with its receiver and type arguments.
type callee struct {
	fn    *types.Func
	recv  *value
	targs []types.Type
}

// bind makes the frame of a call. It reports false for a function with no source.
func (p program) bind(c callee, args []*value, depth int) (*frame, bool) {
	src, ok := p.funcs[c.fn.Origin()]
	if !ok || depth > maxDepth {
		return nil, false
	}
	f := &frame{source: src, vars: map[types.Object]*value{}, tparams: map[*types.TypeParam]types.Type{}, depth: depth}
	sig, ok := c.fn.Origin().Type().(*types.Signature)
	if !ok {
		return nil, false
	}
	for i, targ := range c.targs {
		if i < sig.TypeParams().Len() {
			f.tparams[sig.TypeParams().At(i)] = targ
		}
	}
	if recv := sig.RecvTypeParams(); recv.Len() > 0 && c.recv != nil {
		if named := namedOf(c.recv.typ); named != nil {
			for i := range recv.Len() {
				if i < named.TypeArgs().Len() {
					f.tparams[recv.At(i)] = named.TypeArgs().At(i)
				}
			}
		}
	}
	define := func(list *ast.FieldList, values []*value) {
		if list == nil {
			return
		}
		i := 0
		for _, field := range list.List {
			for _, name := range field.Names {
				obj := src.pkg.TypesInfo.Defs[name]
				if obj != nil {
					if i < len(values) && values[i] != nil {
						f.vars[obj] = values[i]
					} else {
						f.vars[obj] = &value{typ: f.subst(obj.Type())}
					}
				}
				i++
			}
		}
	}
	define(src.decl.Recv, []*value{c.recv})
	define(src.decl.Type.Params, args)
	return f, true
}

// subst replaces the type parameters of t by the types of the frame.
func (f *frame) subst(t types.Type) types.Type {
	switch u := types.Unalias(t).(type) {
	case *types.TypeParam:
		if s, ok := f.tparams[u]; ok {
			return s
		}
	case *types.Pointer:
		return types.NewPointer(f.subst(u.Elem()))
	case *types.Slice:
		return types.NewSlice(f.subst(u.Elem()))
	case *types.Named:
		if u.TypeArgs().Len() == 0 {
			return u
		}
		args := make([]types.Type, u.TypeArgs().Len())
		for i := range args {
			args[i] = f.subst(u.TypeArgs().At(i))
		}
		if out, err := types.Instantiate(nil, u.Origin(), args, false); err == nil {
			return out
		}
	}
	return t
}

func (f *frame) typeOf(e ast.Expr) types.Type {
	if t := f.pkg.TypesInfo.TypeOf(e); t != nil {
		return f.subst(t)
	}
	return types.Typ[types.Invalid]
}

// namedOf returns the named type of t or of the type t points to.
func namedOf(t types.Type) *types.Named {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	named, _ := t.(*types.Named)
	return named
}

// callOf resolves the function a call runs, with its receiver. A call of an interface method
// with a receiver of unknown type, or of a function value, resolves to nothing.
func (p program) callOf(f *frame, call *ast.CallExpr) (callee, bool) {
	fun := ast.Unparen(call.Fun)
	switch ix := fun.(type) {
	case *ast.IndexExpr:
		fun = ix.X
	case *ast.IndexListExpr:
		fun = ix.X
	}
	var id *ast.Ident
	var recv *value
	switch x := fun.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
		if sel, ok := f.pkg.TypesInfo.Selections[x]; ok {
			if sel.Kind() != types.MethodVal {
				return callee{}, false
			}
			recv = p.eval(f, x.X)
			return p.method(recv, x.Sel.Name, sel.Obj().Pkg())
		}
	default:
		return callee{}, false
	}
	fn, ok := f.pkg.TypesInfo.Uses[id].(*types.Func)
	if !ok {
		return callee{}, false
	}
	c := callee{fn: fn}
	if inst, ok := f.pkg.TypesInfo.Instances[id]; ok {
		for i := range inst.TypeArgs.Len() {
			c.targs = append(c.targs, f.subst(inst.TypeArgs.At(i)))
		}
	}
	return c, true
}

// method looks up the method of the type of recv. A promoted method runs on the embedded
// field.
func (p program) method(recv *value, name string, pkg *types.Package) (callee, bool) {
	if types.IsInterface(recv.typ) {
		return callee{}, false
	}
	obj, index, _ := types.LookupFieldOrMethod(recv.typ, true, pkg, name)
	fn, ok := obj.(*types.Func)
	if !ok {
		return callee{}, false
	}
	recv, ok = walk(recv, index[:len(index)-1])
	if !ok || types.IsInterface(recv.typ) {
		return callee{}, false
	}
	return callee{fn: fn, recv: recv}, true
}

// as is v held in a field of type t: a field of an interface keeps the type of the value.
func as(v *value, t types.Type) *value {
	if types.IsInterface(t) {
		return v
	}
	out := *v
	out.typ = t
	return &out
}

// walk follows the fields of an index path, those of embedded types included.
func walk(v *value, index []int) (*value, bool) {
	for _, i := range index {
		t := v.typ.Underlying()
		if ptr, ok := t.(*types.Pointer); ok {
			t = ptr.Elem().Underlying()
		}
		st, ok := t.(*types.Struct)
		if !ok {
			return nil, false
		}
		v = field(v, st.Field(i))
	}
	return v, true
}

func field(v *value, fd *types.Var) *value {
	if x, ok := v.fields[fd.Name()]; ok {
		return x
	}
	// A field a composite literal leaves out is zero.
	out := &value{typ: fd.Type(), zero: v.fields != nil}
	if basic, ok := fd.Type().Underlying().(*types.Basic); ok && out.zero {
		switch {
		case basic.Info()&types.IsBoolean != 0:
			out.con = constant.MakeBool(false)
		case basic.Info()&types.IsInteger != 0:
			out.con = constant.MakeInt64(0)
		case basic.Info()&types.IsString != 0:
			out.con = constant.MakeString("")
		}
	}
	return out
}

// eval evaluates an expression of the frame.
func (p program) eval(f *frame, e ast.Expr) *value {
	info := f.pkg.TypesInfo
	if tv, ok := info.Types[e]; ok && tv.Value != nil {
		return &value{typ: f.subst(tv.Type), con: tv.Value}
	}
	if tv, ok := info.Types[e]; ok && tv.IsNil() {
		return &value{typ: f.typeOf(e), zero: true}
	}
	opaque := &value{typ: f.typeOf(e)}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return p.eval(f, x.X)
	case *ast.StarExpr:
		return p.eval(f, x.X)
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			v := *p.eval(f, x.X)
			v.typ = opaque.typ
			return &v
		}
	case *ast.Ident:
		if v := p.local(f, info.ObjectOf(x)); v != nil {
			return v
		}
	case *ast.SelectorExpr:
		sel, ok := info.Selections[x]
		if !ok || sel.Kind() != types.FieldVal {
			return opaque
		}
		v := p.eval(f, x.X)
		obj, index, _ := types.LookupFieldOrMethod(v.typ, true, sel.Obj().Pkg(), x.Sel.Name)
		if _, ok := obj.(*types.Var); ok {
			if out, ok := walk(v, index); ok {
				return out
			}
		}
	case *ast.SliceExpr:
		if x.Low == nil && x.High == nil {
			v := *p.eval(f, x.X)
			v.typ = opaque.typ
			return &v
		}
	case *ast.BinaryExpr:
		a, b := p.eval(f, x.X), p.eval(f, x.Y)
		if a.con != nil && b.con != nil && (x.Op == token.EQL || x.Op == token.NEQ) {
			return &value{typ: opaque.typ, con: constant.MakeBool(constant.Compare(a.con, x.Op, b.con))}
		}
	case *ast.CompositeLit:
		return p.literal(f, x)
	case *ast.CallExpr:
		return p.call(f, x)
	}
	return opaque
}

// local is the value of a variable: an argument, or a local that one statement of the
// function body assigns.
func (p program) local(f *frame, obj types.Object) *value {
	if obj == nil {
		return nil
	}
	if v, ok := f.vars[obj]; ok {
		return v
	}
	f.vars[obj] = &value{typ: f.subst(obj.Type())} // ends a self reference
	v := p.assigned(f, obj)
	f.vars[obj] = v
	return v
}

// assigned is the value the statements of the function body give obj, when the assignments
// that run are fixed: those of the body itself, and those of an if on a constant.
func (p program) assigned(f *frame, obj types.Object) *value {
	// A write to a field or to an item of obj counts too: no scan finds it, so obj is unknown.
	all := countAssigns(f, obj, f.decl.Body.List)
	var rhs ast.Expr
	var scan func(list []ast.Stmt)
	scan = func(list []ast.Stmt) {
		for _, stmt := range list {
			if body, ok := p.constantBranch(f, stmt); ok {
				all += countAssigns(f, obj, body) - countAssigns(f, obj, []ast.Stmt{stmt})
				scan(body)
				continue
			}
			s, ok := stmt.(*ast.AssignStmt)
			if !ok || len(s.Lhs) != len(s.Rhs) {
				continue
			}
			for i, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && f.pkg.TypesInfo.ObjectOf(id) == obj {
					all--
					rhs = s.Rhs[i]
				}
			}
		}
	}
	scan(f.decl.Body.List)
	if rhs == nil || all != 0 {
		return &value{typ: f.subst(obj.Type())}
	}
	return p.eval(f, rhs)
}

// rootIdent is the variable an assignment writes to.
func rootIdent(e ast.Expr) *ast.Ident {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return x
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// countAssigns counts the assignments of list to obj or to a part of it.
func countAssigns(f *frame, obj types.Object, list []ast.Stmt) int {
	n := 0
	for _, stmt := range list {
		ast.Inspect(stmt, func(node ast.Node) bool {
			if s, ok := node.(*ast.AssignStmt); ok {
				for _, lhs := range s.Lhs {
					if id := rootIdent(lhs); id != nil && f.pkg.TypesInfo.ObjectOf(id) == obj {
						n++
					}
				}
			}
			return true
		})
	}
	return n
}

func (p program) literal(f *frame, lit *ast.CompositeLit) *value {
	out := &value{typ: f.typeOf(lit)}
	under := out.typ.Underlying()
	if ptr, ok := under.(*types.Pointer); ok {
		under = ptr.Elem().Underlying()
	}
	switch t := under.(type) {
	case *types.Struct:
		out.fields = map[string]*value{}
		for i, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok {
					for j := range t.NumFields() {
						if t.Field(j).Name() == key.Name {
							out.fields[key.Name] = as(p.eval(f, kv.Value), t.Field(j).Type())
						}
					}
				}
			} else if i < t.NumFields() {
				out.fields[t.Field(i).Name()] = as(p.eval(f, elt), t.Field(i).Type())
			}
		}
	case *types.Slice, *types.Array:
		out.list = true
		for _, elt := range lit.Elts {
			out.items = append(out.items, p.eval(f, elt))
		}
	}
	return out
}

func (p program) call(f *frame, call *ast.CallExpr) *value {
	opaque := &value{typ: f.typeOf(call)}
	if tv, ok := f.pkg.TypesInfo.Types[call.Fun]; ok && tv.IsType() && len(call.Args) == 1 {
		v := *p.eval(f, call.Args[0])
		v.typ = opaque.typ
		return &v
	}
	// The entity type of a typed id is that of its kind.
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == "Runtime" && len(call.Args) == 0 {
		if v, ok := p.runtimeID(f, p.eval(f, sel.X), opaque.typ); ok {
			return v
		}
	}
	c, ok := p.callOf(f, call)
	if !ok {
		return opaque
	}
	args := make([]*value, len(call.Args))
	for i, a := range call.Args {
		args[i] = p.eval(f, a)
	}
	if v := p.run(c, args, f.depth+1); v != nil {
		return v
	}
	return opaque
}

// runtimeID is the Runtime of an entity.ID or entity.FieldID, with the entity type in Type.
func (p program) runtimeID(f *frame, id *value, typ types.Type) (*value, bool) {
	named := namedOf(id.typ)
	if named == nil || named.TypeArgs().Len() != 1 || !strings.HasSuffix(named.Obj().Pkg().Path(), "internal/domain/entity") {
		return nil, false
	}
	kind := &value{typ: named.TypeArgs().At(0)}
	out := &value{typ: typ, fields: map[string]*value{}}
	if c, ok := p.method(kind, "Type", named.Obj().Pkg()); ok {
		if t := p.run(c, nil, f.depth+1); t != nil {
			out.fields["Type"] = t
		}
	}
	return out, true
}

// run evaluates the returns of a function. It returns nil for a function with no source or
// no single result.
func (p program) run(c callee, args []*value, depth int) *value {
	f, ok := p.bind(c, args, depth)
	if !ok {
		return nil
	}
	results, _ := p.returns(f, f.decl.Body.List)
	if len(results) == 0 || results[0] == nil {
		return nil
	}
	for _, r := range results[1:] {
		if r.key() != results[0].key() {
			return &value{typ: results[0].typ, many: true}
		}
	}
	return results[0]
}

// returns are the values the statements return, and whether they always return. A switch on a
// constant runs its matching case only.
func (p program) returns(f *frame, list []ast.Stmt) (out []*value, done bool) {
	for _, stmt := range list {
		if body, ok := p.constantBranch(f, stmt); ok {
			got, ended := p.returns(f, body)
			out = append(out, got...)
			if ended {
				return out, true
			}
			continue
		}
		ast.Inspect(stmt, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				if len(s.Results) == 1 {
					out = append(out, p.eval(f, s.Results[0]))
				} else {
					out = append(out, nil)
				}
			}
			return true
		})
		if _, ok := stmt.(*ast.ReturnStmt); ok {
			return out, true
		}
	}
	return out, false
}

// constantBranch is the statements an if or a switch on a constant runs.
func (p program) constantBranch(f *frame, stmt ast.Stmt) ([]ast.Stmt, bool) {
	if s, ok := stmt.(*ast.IfStmt); ok {
		if s.Init != nil {
			return nil, false
		}
		cond := p.eval(f, s.Cond)
		switch {
		case cond.con == nil || cond.con.Kind() != constant.Bool:
			return nil, false
		case constant.BoolVal(cond.con):
			return s.Body.List, true
		case s.Else != nil:
			return []ast.Stmt{s.Else}, true
		}
		return nil, true
	}
	s, ok := stmt.(*ast.SwitchStmt)
	if !ok || s.Tag == nil || s.Init != nil {
		return nil, false
	}
	tag := p.eval(f, s.Tag)
	if tag.con == nil {
		return nil, false
	}
	var fallback []ast.Stmt
	for _, c := range s.Body.List {
		clause, ok := c.(*ast.CaseClause)
		if !ok {
			return nil, false
		}
		if clause.List == nil {
			fallback = clause.Body
		}
		for _, e := range clause.List {
			v := p.eval(f, e)
			if v.con == nil {
				return nil, false
			}
			if constant.Compare(tag.con, token.EQL, v.con) {
				return clause.Body, true
			}
		}
	}
	return fallback, true
}
