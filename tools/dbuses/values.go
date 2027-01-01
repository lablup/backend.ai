package main

import (
	"go/ast"
	"go/token"
	"slices"
)

// mapKey stands for the keys of a map that a range statement reads.
type mapKey struct{ ast.Expr }

// values returns the expressions expr may evaluate to, following variables and the elements,
// keys and fields of composite literals. It reports false when one of them cannot be decided.
func (r *reader) values(expr ast.Expr, names fileImports, seen map[string]bool) ([]ast.Expr, bool) {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return r.values(e.X, names, seen)
	case *ast.Ident:
		return r.variableValues(e.Name, names, seen)
	case *ast.IndexExpr:
		return r.partsOf(e.X, names, seen, elements)
	case mapKey:
		return r.partsOf(e.Expr, names, seen, mapKeys)
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == names.schema {
			return []ast.Expr{e}, true
		}
		return r.partsOf(e.X, names, seen, func(c *ast.CompositeLit) ([]ast.Expr, bool) { return field(c, e.Sel.Name) })
	}
	return []ast.Expr{expr}, true
}

func (r *reader) variableValues(name string, names fileImports, seen map[string]bool) ([]ast.Expr, bool) {
	if seen[name] {
		return nil, true
	}
	assigned, ok := names.assigned[name]
	if !ok {
		return nil, false
	}
	seen[name] = true
	defer delete(seen, name)
	var out []ast.Expr
	for _, value := range assigned {
		values, ok := r.values(value, names, seen)
		if !ok {
			return nil, false
		}
		out = append(out, values...)
	}
	return out, true
}

// partsOf returns the values of the parts that part takes from the composite literals of expr.
// A literal held by a variable that is used in another way may have changed, and is not read.
func (r *reader) partsOf(expr ast.Expr, names fileImports, seen map[string]bool, part func(*ast.CompositeLit) ([]ast.Expr, bool)) ([]ast.Expr, bool) {
	if id, ok := expr.(*ast.Ident); ok && names.escaped[id.Name] {
		return nil, false
	}
	containers, ok := r.values(expr, names, seen)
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
			values, ok := r.values(p, names, seen)
			if !ok {
				return nil, false
			}
			out = append(out, values...)
		}
	}
	return out, true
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

// escapes returns the names of the declaration that are used other than to range over them,
// to take an element, a field or the length of them, or to assign to them. A composite
// literal held by such a name may be changed through that use.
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
		case *ast.Ident:
			if !allowed[n] {
				out[n.Name] = true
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
