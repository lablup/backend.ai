package main

import (
	"go/ast"
	"go/token"
	"slices"
)

// mapKey stands for the keys of a map that a range statement reads.
type mapKey struct{ ast.Expr }

// values returns the expressions expr may evaluate to, following variables, string
// conversions and the elements, keys and fields of composite literals. It reports false unless
// every one is proven, so also when expr depends on itself. active holds the expressions that
// are being read.
//
// A slice and a map are references, which any use may change through another name. One is read
// only where it is written in place or held by variables that are only read; an element or a
// field is read further only when it is copied, as an array and a struct are.
func (r *reader) values(expr ast.Expr, names fileImports, active map[ast.Expr]bool) ([]ast.Expr, bool) {
	if active[expr] {
		return nil, false
	}
	active[expr] = true
	defer delete(active, expr)
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return r.values(e.X, names, active)
	case *ast.CallExpr:
		if fn, ok := e.Fun.(*ast.Ident); ok && fn.Name == "string" && len(e.Args) == 1 {
			return r.values(e.Args[0], names, active)
		}
	case *ast.Ident:
		return r.variableValues(e.Name, names, active)
	case *ast.IndexExpr:
		return r.partsOf(e.X, names, active, elements)
	case mapKey:
		return r.partsOf(e.Expr, names, active, mapKeys)
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == names.schema {
			return []ast.Expr{e}, true
		}
		return r.partsOf(e.X, names, active, func(c *ast.CompositeLit) ([]ast.Expr, bool) { return field(c, e.Sel.Name) })
	}
	return []ast.Expr{expr}, true
}

// variableValues returns the values assigned to the variable. A composite literal held by a
// variable that is used other than to read it may have changed, and is not one.
func (r *reader) variableValues(name string, names fileImports, active map[ast.Expr]bool) ([]ast.Expr, bool) {
	assigned, ok := names.assigned[name]
	if !ok {
		return nil, false
	}
	var out []ast.Expr
	for _, value := range assigned {
		values, ok := r.values(value, names, active)
		if !ok {
			return nil, false
		}
		out = append(out, values...)
	}
	if names.escaped[name] && slices.ContainsFunc(out, composite) {
		return nil, false
	}
	// A method may change what it is called on.
	if slices.ContainsFunc(names.selected[name], func(sel *ast.SelectorExpr) bool {
		return slices.ContainsFunc(out, func(value ast.Expr) bool { return !readsField(value, sel) })
	}) {
		return nil, false
	}
	return out, true
}

// partsOf returns the values of the parts that part takes from the composite literals of expr.
func (r *reader) partsOf(expr ast.Expr, names fileImports, active map[ast.Expr]bool, part func(*ast.CompositeLit) ([]ast.Expr, bool)) ([]ast.Expr, bool) {
	containers, ok := r.values(expr, names, active)
	if !ok {
		return nil, false
	}
	var out []ast.Expr
	for _, container := range containers {
		lit, ok := container.(*ast.CompositeLit)
		if !ok {
			return nil, false
		}
		parts, ok := part(lit)
		if !ok {
			return nil, false
		}
		for _, p := range parts {
			values, ok := r.values(p, names, active)
			if !ok || slices.ContainsFunc(values, reference) {
				return nil, false
			}
			out = append(out, values...)
		}
	}
	return out, true
}

func composite(expr ast.Expr) bool {
	_, ok := expr.(*ast.CompositeLit)
	return ok
}

// readsField reports whether sel is proven to read a field of value: value is a composite
// literal, and every selector of sel names a field that its type spells. Any other selector may
// be a method.
func readsField(value ast.Expr, sel *ast.SelectorExpr) bool {
	lit, ok := value.(*ast.CompositeLit)
	if !ok {
		return false
	}
	_, ok = typeAt(lit.Type, sel)
	return ok
}

// typeAt returns the type of expr when the variable it starts with has the type root, as far as
// the types written in place tell it.
func typeAt(root ast.Expr, expr ast.Expr) (ast.Expr, bool) {
	switch e := expr.(type) {
	case *ast.Ident:
		return root, true
	case *ast.ParenExpr:
		return typeAt(root, e.X)
	case *ast.IndexExpr:
		switch t := outerType(root, e.X).(type) {
		case *ast.ArrayType:
			return t.Elt, true
		case *ast.MapType:
			return t.Value, true
		}
	case *ast.SelectorExpr:
		if t, ok := outerType(root, e.X).(*ast.StructType); ok {
			for _, f := range t.Fields.List {
				if slices.ContainsFunc(f.Names, func(n *ast.Ident) bool { return n.Name == e.Sel.Name }) {
					return f.Type, true
				}
			}
		}
	}
	return nil, false
}

// outerType is typeAt, nil when the type is not told.
func outerType(root ast.Expr, expr ast.Expr) ast.Expr {
	t, _ := typeAt(root, expr)
	return t
}

// reference reports whether expr is a composite literal that is not copied when it is taken
// from another one: everything but an array and a struct.
func reference(expr ast.Expr) bool {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	switch t := lit.Type.(type) {
	case *ast.ArrayType:
		return t.Len == nil
	case *ast.StructType:
		return false
	}
	return true
}

// elements returns the elements of a slice, an array or a map literal. An element written
// without its type gets the type of the container.
func elements(lit *ast.CompositeLit) ([]ast.Expr, bool) {
	var elem ast.Expr
	switch t := lit.Type.(type) {
	case *ast.ArrayType:
		elem = t.Elt
	case *ast.MapType:
		elem = t.Value
	default:
		return nil, false
	}
	var out []ast.Expr
	for _, e := range lit.Elts {
		if pair, ok := e.(*ast.KeyValueExpr); ok {
			e = pair.Value
		}
		out = append(out, typed(e, elem))
	}
	return out, true
}

func mapKeys(lit *ast.CompositeLit) ([]ast.Expr, bool) {
	t, ok := lit.Type.(*ast.MapType)
	if !ok {
		return nil, false
	}
	var out []ast.Expr
	for _, e := range lit.Elts {
		pair, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return nil, false
		}
		out = append(out, typed(pair.Key, t.Key))
	}
	return out, true
}

func typed(expr, typ ast.Expr) ast.Expr {
	if lit, ok := expr.(*ast.CompositeLit); ok && lit.Type == nil {
		out := *lit
		out.Type = typ
		return &out
	}
	return expr
}

// field returns the value of the field of a literal of a struct type written in place.
func field(lit *ast.CompositeLit, name string) ([]ast.Expr, bool) {
	t, ok := lit.Type.(*ast.StructType)
	if !ok {
		return nil, false
	}
	var declared []string
	for _, f := range t.Fields.List {
		for _, n := range f.Names {
			declared = append(declared, n.Name)
		}
		// An embedded field takes a position too.
		if len(f.Names) == 0 {
			declared = append(declared, "")
		}
	}
	index := slices.Index(declared, name)
	for i, e := range lit.Elts {
		if pair, ok := e.(*ast.KeyValueExpr); ok {
			if key, ok := pair.Key.(*ast.Ident); ok && key.Name == name {
				return []ast.Expr{pair.Value}, true
			}
		} else if i == index {
			return []ast.Expr{e}, true
		}
	}
	return nil, false
}

// escapes returns the names of the declaration that are sliced, or used other than to range
// over them, to take an element, a field or the length of them, or to assign to them. A
// composite literal held by such a name may be changed through that use.
func escapes(decl ast.Decl) map[string]bool {
	allowed := map[*ast.Ident]bool{}
	allow := func(exprs ...ast.Expr) {
		for _, e := range exprs {
			if id, ok := e.(*ast.Ident); ok {
				allowed[id] = true
			}
		}
	}
	out := map[string]bool{}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.RangeStmt:
			allow(n.X, n.Key, n.Value)
		case *ast.IndexExpr:
			allow(n.X)
		case *ast.SelectorExpr:
			allow(n.X, n.Sel)
		case *ast.KeyValueExpr:
			allow(n.Key)
		case *ast.CallExpr:
			if fn, ok := n.Fun.(*ast.Ident); ok && fn.Name == "len" {
				allow(n.Args...)
			}
		case *ast.AssignStmt:
			if n.Tok == token.ASSIGN || n.Tok == token.DEFINE {
				allow(n.Lhs...)
			}
		case *ast.ValueSpec:
			for _, name := range n.Names {
				allow(name)
			}
		case *ast.Field:
			for _, name := range n.Names {
				allow(name)
			}
		case *ast.SliceExpr:
			// A slice of an array shares it.
			if id, ok := root(n.X).(*ast.Ident); ok {
				out[id.Name] = true
			}
		case *ast.Ident:
			if !allowed[n] {
				out[n.Name] = true
			}
		}
		return true
	})
	return out
}

// selections returns the selectors of the declaration by the variable they start with.
func selections(decl ast.Decl) map[string][]*ast.SelectorExpr {
	out := map[string][]*ast.SelectorExpr{}
	ast.Inspect(decl, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := root(sel.X).(*ast.Ident); ok {
				out[id.Name] = append(out[id.Name], sel)
			}
		}
		return true
	})
	return out
}

// root returns the variable an element, a field or a pointed value is a part of.
func root(expr ast.Expr) ast.Expr {
	for {
		switch e := expr.(type) {
		case *ast.IndexExpr:
			expr = e.X
		case *ast.SelectorExpr:
			expr = e.X
		case *ast.StarExpr:
			expr = e.X
		case *ast.ParenExpr:
			expr = e.X
		default:
			return expr
		}
	}
}
