package migration

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"
)

// The body of a DO block or of a function is DDL free only when every statement of it is one
// `harmless` accepts and every text it runs is a constant query or DML. Anything else, a text
// that cannot be read included, may be DDL.

// routine is the body of a function or a DO block. create is a CREATE FUNCTION statement
// with that body, which the PL/pgSQL parser takes.
type routine struct {
	language, body, create string
}

func doRoutine(stmt *pg.DoStmt) routine {
	r := routine{language: "plpgsql"}
	for _, node := range stmt.GetArgs() {
		switch def := node.GetDefElem(); def.GetDefname() {
		case "as":
			r.body = def.GetArg().GetString_().GetSval()
		case "language":
			r.language = def.GetArg().GetString_().GetSval()
		}
	}
	r.create = "CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $hashes$" + r.body + "$hashes$"
	return r
}

func functionRoutine(stmt *pg.CreateFunctionStmt, src string) routine {
	r := routine{language: "sql", create: src}
	for _, node := range stmt.GetOptions() {
		switch def := node.GetDefElem(); def.GetDefname() {
		case "as":
			// The list holds the body, or the library and the symbol of a C function.
			if items := def.GetArg().GetList().GetItems(); len(items) > 0 {
				r.body = items[0].GetString_().GetSval()
			}
		case "language":
			r.language = def.GetArg().GetString_().GetSval()
		}
	}
	return r
}

// argumentTypes returns the types of the input arguments of a function.
func argumentTypes(stmt *pg.CreateFunctionStmt) string {
	var out []string
	for _, node := range stmt.GetParameters() {
		p := node.GetFunctionParameter()
		if p.GetMode() == pg.FunctionParameterMode_FUNC_PARAM_OUT || p.GetMode() == pg.FunctionParameterMode_FUNC_PARAM_TABLE {
			continue
		}
		out = append(out, qualifiedName(names(p.GetArgType().GetNames())))
	}
	return strings.Join(out, ",")
}

// harmless reports whether the statement leaves the schema as it is: DML, a session setting
// and DDL on a temporary object. It records the temporary objects.
func (h *history) harmless(node *pg.Node) bool {
	switch n := node.GetNode().(type) {
	case *pg.Node_SelectStmt:
		return n.SelectStmt.GetIntoClause() == nil
	case *pg.Node_InsertStmt, *pg.Node_UpdateStmt, *pg.Node_DeleteStmt, *pg.Node_MergeStmt,
		*pg.Node_VariableSetStmt, *pg.Node_ConstraintsSetStmt, *pg.Node_VacuumStmt,
		*pg.Node_LockStmt, *pg.Node_TruncateStmt, *pg.Node_RefreshMatViewStmt:
		return true
	case *pg.Node_CreateStmt:
		return h.temporaryMade(n.CreateStmt.GetRelation())
	case *pg.Node_CreateTableAsStmt:
		return h.temporaryMade(n.CreateTableAsStmt.GetInto().GetRel())
	case *pg.Node_ViewStmt:
		return h.temporaryMade(n.ViewStmt.GetView())
	case *pg.Node_CreateSeqStmt:
		return h.temporaryMade(n.CreateSeqStmt.GetSequence())
	case *pg.Node_IndexStmt:
		return h.temporary(n.IndexStmt.GetRelation())
	case *pg.Node_AlterTableStmt:
		return h.temporary(n.AlterTableStmt.GetRelation())
	case *pg.Node_AlterSeqStmt:
		return h.temporary(n.AlterSeqStmt.GetSequence())
	case *pg.Node_RenameStmt:
		return n.RenameStmt.GetRelation() != nil && h.temporary(n.RenameStmt.GetRelation())
	case *pg.Node_DropStmt:
		return h.dropsTemporary(n.DropStmt)
	}
	return false
}

// temporaryMade records a relation a statement creates, when it is a temporary one.
func (h *history) temporaryMade(rel *pg.RangeVar) bool {
	if !h.temporary(rel) {
		return false
	}
	h.temp[rel.GetRelname()] = true
	return true
}

// dropsTemporary reports whether every object of a DROP is a temporary one.
func (h *history) dropsTemporary(stmt *pg.DropStmt) bool {
	var dropped []string
	for _, node := range stmt.GetObjects() {
		parts := droppedName(stmt.GetRemoveType(), node)
		if !h.isTemporary(parts) {
			return false
		}
		dropped = append(dropped, parts[len(parts)-1])
	}
	for _, name := range dropped {
		delete(h.temp, name)
	}
	return true
}

// callsDDL reports whether one of the functions may run DDL.
func (h *history) callsDDL(functions []string, seen map[string]bool) bool {
	return slices.ContainsFunc(functions, func(name string) bool {
		r, ok := h.routines[name]
		if !ok || seen[name] {
			return false
		}
		seen[name] = true
		return h.runsDDL(r, seen)
	})
}

// runsDDL reports whether the body may run DDL.
func (h *history) runsDDL(r routine, seen map[string]bool) bool {
	toks, err := tokens(r.body)
	if err != nil || h.callsDDL(calls(toks), seen) {
		return true
	}
	switch r.language {
	case "sql":
		return !h.harmlessSQL(r.body)
	case "plpgsql":
		out, err := pgquery.ParsePlPgSqlToJSON(r.create)
		if err != nil {
			return true
		}
		var tree any
		return json.Unmarshal([]byte(out), &tree) != nil || !h.harmlessTree(tree)
	}
	return true
}

func (h *history) harmlessSQL(src string) bool {
	tree, err := pgquery.Parse(src)
	if err != nil {
		return false
	}
	return !slices.ContainsFunc(tree.GetStmts(), func(raw *pg.RawStmt) bool { return !h.harmless(raw.GetStmt()) })
}

// harmlessTree walks the tree the PL/pgSQL parser gives: the statements it holds and the
// texts it runs.
func (h *history) harmlessTree(node any) bool {
	switch v := node.(type) {
	case []any:
		return !slices.ContainsFunc(v, func(item any) bool { return !h.harmlessTree(item) })
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			ok := true
			switch key {
			case "PLpgSQL_stmt_execsql":
				ok = h.harmlessSQL(expression(v[key], "sqlstmt"))
			case "PLpgSQL_stmt_call":
				ok = false
			case "PLpgSQL_stmt_dynexecute", "PLpgSQL_stmt_dynfors":
				ok = constantQuery(expression(v[key], "query"))
			case "dynquery": // RETURN QUERY EXECUTE, OPEN FOR EXECUTE
				ok = constantQuery(expression(v, key))
			}
			if !ok || !h.harmlessTree(v[key]) {
				return false
			}
		}
	}
	return true
}

// expression returns the text of the expression in the field of a node.
func expression(node any, field string) string {
	m, _ := node.(map[string]any)
	m, _ = m[field].(map[string]any)
	m, _ = m["PLpgSQL_expr"].(map[string]any)
	text, _ := m["query"].(string)
	return text
}

// constantQuery reports whether the text of an EXECUTE is a constant, alone or as the format
// of `format`, that starts a query or DML.
func constantQuery(text string) bool {
	toks, err := tokens(text)
	if err != nil {
		return false
	}
	if len(toks) > 1 && strings.EqualFold(toks[0].text, "pg_catalog") && toks[1].text == "." {
		toks = toks[2:]
	}
	if len(toks) > 1 && strings.EqualFold(toks[0].text, "format") && toks[1].text == "(" {
		toks = toks[2:]
	}
	if len(toks) == 0 || toks[0].kind != pg.Token_SCONST {
		return false
	}
	run, err := tokens(unquote(toks[0].text))
	if err != nil || len(run) == 0 || isWord(run, ";") {
		return false
	}
	verbs := []string{"select", "insert", "update", "delete", "with"}
	return slices.Contains(verbs, strings.ToLower(run[0].text))
}
