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
	// A slice, a map or an array has no field, so what is selected of it is a method, which may
	// change it.
	if names.selected[name] && slices.ContainsFunc(out, indexed) {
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

// indexed reports whether expr is a composite literal of a slice, an array or a map type.
func indexed(expr ast.Expr) bool {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	switch lit.Type.(type) {
	case *ast.ArrayType, *ast.MapType:
		return true
	}
	return false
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

// selections returns the names of the declaration that something is selected of, and those a
// method is called on through an element.
func selections(decl ast.Decl) map[string]bool {
	out := map[string]bool{}
	mark := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok {
			out[id.Name] = true
		}
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			mark(n.X)
		case *ast.CallExpr:
			if fn, ok := n.Fun.(*ast.SelectorExpr); ok {
				mark(root(fn.X))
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
