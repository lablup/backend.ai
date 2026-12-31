package migration

import (
	"maps"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// apply adds the current statement to what it changes. It reports false for a statement that
// is not part of the schema: DML and DDL on a temporary table.
func (h *history) apply(node *pg.Node) bool {
	switch n := node.GetNode().(type) {
	case *pg.Node_InsertStmt, *pg.Node_UpdateStmt, *pg.Node_DeleteStmt, *pg.Node_MergeStmt:
		return h.callsFunction() && h.every()
	case *pg.Node_VariableSetStmt, *pg.Node_ConstraintsSetStmt, *pg.Node_VacuumStmt,
		*pg.Node_LockStmt, *pg.Node_TruncateStmt, *pg.Node_RefreshMatViewStmt:
		return false
	case *pg.Node_SelectStmt:
		// The INTO of a UNION is on its leftmost SELECT.
		leftmost := n.SelectStmt
		for leftmost.GetLarg() != nil {
			leftmost = leftmost.GetLarg()
		}
		if into := leftmost.GetIntoClause(); into != nil {
			h.other(into.GetRel().GetRelname())
			return h.every()
		}
		return h.callsFunction() && h.every()
	case *pg.Node_DoStmt:
		return h.do(n.DoStmt)
	case *pg.Node_CreateStmt:
		return h.createTable(n.CreateStmt)
	case *pg.Node_CreateTableAsStmt:
		rel := n.CreateTableAsStmt.GetInto().GetRel()
		if h.temporary(rel) {
			h.temp[rel.GetRelname()] = true
			return false
		}
		h.other(rel.GetRelname())
	case *pg.Node_AlterTableStmt:
		return h.alterTable(n.AlterTableStmt)
	case *pg.Node_IndexStmt:
		if h.temporary(n.IndexStmt.GetRelation()) {
			return false
		}
		name, _ := tableName(n.IndexStmt.GetRelation())
		h.indexes[n.IndexStmt.GetIdxname()] = name
		return h.on(name)
	case *pg.Node_CreateTrigStmt:
		if h.temporary(n.CreateTrigStmt.GetRelation()) {
			return false
		}
		name, _ := tableName(n.CreateTrigStmt.GetRelation())
		return h.on(name)
	case *pg.Node_DropStmt:
		return h.drop(n.DropStmt)
	case *pg.Node_RenameStmt:
		return h.rename(n.RenameStmt)
	case *pg.Node_CreateFunctionStmt:
		h.createFunction(n.CreateFunctionStmt)
	case *pg.Node_ViewStmt:
		view := n.ViewStmt.GetView()
		if h.temporary(view) {
			h.temp[view.GetRelname()] = true
			return false
		}
		h.other(view.GetRelname())
	}
	return h.every()
}

// callsFunction reports whether the statement names a function a migration made.
func (h *history) callsFunction() bool {
	return slices.ContainsFunc(h.words, func(word string) bool {
		return h.functions[word] != nil
	})
}

// do changes every table when the body has a word that may change the schema.
func (h *history) do(stmt *pg.DoStmt) bool {
	for _, node := range stmt.GetArgs() {
		if def := node.GetDefElem(); def.GetDefname() == "language" && def.GetArg().GetString_().GetSval() != "plpgsql" {
			return h.every()
		}
	}
	ddl := []string{"execute", "create", "alter", "drop", "truncate", "comment", "grant", "revoke", "perform", "call"}
	changes := slices.ContainsFunc(h.words, func(word string) bool { return slices.Contains(ddl, word) })
	return (changes || h.callsFunction()) && h.every()
}

func (h *history) createFunction(stmt *pg.CreateFunctionStmt) {
	parts := names(stmt.GetFuncname())
	name, temporary := functionName(parts), len(parts) > 1 && parts[0] == "pg_temp"
	f := h.functions[name]
	arguments := argumentTypes(stmt)
	if f == nil {
		f = &hashedFunction{arguments: arguments, temporary: temporary}
		h.functions[name] = f
	}
	f.overloaded = f.overloaded || f.arguments != arguments || f.temporary != temporary
	f.temporary = f.temporary && temporary
	f.words = append(f.words, h.words...)
	for _, node := range stmt.GetOptions() {
		if def := node.GetDefElem(); def.GetDefname() == "language" {
			language := def.GetArg().GetString_().GetSval()
			f.unknown = f.unknown || language != "sql" && language != "plpgsql"
		}
	}
}

// argumentTypes returns the types of the input arguments of a function, an array marked.
func argumentTypes(stmt *pg.CreateFunctionStmt) string {
	var out []string
	for _, node := range stmt.GetParameters() {
		p := node.GetFunctionParameter()
		if p.GetMode() == pg.FunctionParameterMode_FUNC_PARAM_OUT || p.GetMode() == pg.FunctionParameterMode_FUNC_PARAM_TABLE {
			continue
		}
		typ := p.GetArgType()
		name := qualifiedName(names(typ.GetNames()))
		if len(typ.GetArrayBounds()) > 0 {
			name += "[]"
		}
		out = append(out, name)
	}
	return strings.Join(out, ",")
}

func (h *history) createTable(stmt *pg.CreateStmt) bool {
	if rel := stmt.GetRelation(); h.temporary(rel) {
		h.temp[rel.GetRelname()] = true
		return false
	}
	name, ok := tableName(stmt.GetRelation())
	// A partition and a typed table are not a table of their own.
	if !ok || stmt.GetPartbound() != nil || stmt.GetOfTypename() != nil {
		h.other(name)
		return h.every()
	}
	table := h.tables[name]
	if table == nil {
		table = &hashedTable{}
		h.tables[name] = table
	}
	if !table.live {
		table.live, table.checks, table.untracked = true, map[string]bool{}, false
	}
	h.on(name)
	if len(stmt.GetInhRelations()) > 0 {
		h.every()
	}
	for _, elem := range stmt.GetTableElts() {
		switch {
		case elem.GetTableLikeClause() != nil:
			h.every()
		case elem.GetColumnDef() != nil:
			for _, con := range elem.GetColumnDef().GetConstraints() {
				h.constraint(name, con.GetConstraint())
			}
		default:
			h.constraint(name, elem.GetConstraint())
		}
	}
	return true
}

// constraint records a constraint of a table, and adds the statement to the parent of a
// foreign key.
func (h *history) constraint(name string, con *pg.Constraint) {
	table := h.tables[name]
	if con.GetContype() == pg.ConstrType_CONSTR_FOREIGN {
		parent, _ := tableName(con.GetPktable())
		h.on(parent)
		// Without a column list Constraints does not record the key.
		table.untracked = table.untracked || len(con.GetPkAttrs()) == 0
		return
	}
	if con.GetConname() == "" {
		return
	}
	table.checks[con.GetConname()] = true
	switch con.GetContype() {
	case pg.ConstrType_CONSTR_PRIMARY, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_EXCLUSION:
		h.indexes[con.GetConname()] = name
	}
}

func (h *history) alterTable(stmt *pg.AlterTableStmt) bool {
	rel := stmt.GetRelation()
	if h.temporary(rel) {
		return false
	}
	name, _ := tableName(rel)
	if stmt.GetObjtype() == pg.ObjectType_OBJECT_INDEX {
		name = h.indexes[name]
	}
	if table := h.tables[name]; table == nil || !table.live {
		return h.every()
	}
	h.on(name)
	for _, node := range stmt.GetCmds() {
		h.alterCommand(name, node.GetAlterTableCmd())
	}
	return true
}

// alterCommand follows the constraints of an ALTER TABLE command.
func (h *history) alterCommand(name string, cmd *pg.AlterTableCmd) {
	table := h.tables[name]
	if cmd.GetBehavior() == pg.DropBehavior_DROP_CASCADE {
		h.every()
	}
	var parents []string
	switch cmd.GetSubtype() {
	case pg.AlterTableType_AT_AddColumn:
		for _, con := range cmd.GetDef().GetColumnDef().GetConstraints() {
			h.constraint(name, con.GetConstraint())
		}
	case pg.AlterTableType_AT_AddConstraint:
		h.constraint(name, cmd.GetDef().GetConstraint())
	case pg.AlterTableType_AT_AddInherit, pg.AlterTableType_AT_DropInherit,
		pg.AlterTableType_AT_AttachPartition, pg.AlterTableType_AT_DetachPartition:
		h.every()
	case pg.AlterTableType_AT_AlterConstraint:
		con := cmd.GetDef().GetConstraint().GetConname()
		parents = h.parents(name, func(fk ForeignKey) bool { return fk.Name == con })
		if len(parents) == 0 {
			h.every()
		}
	case pg.AlterTableType_AT_DropColumn:
		parents = h.parents(name, func(fk ForeignKey) bool { return fk.Column == cmd.GetName() })
		if table.untracked {
			h.every()
		}
	case pg.AlterTableType_AT_DropConstraint:
		parents = h.parents(name, func(fk ForeignKey) bool { return fk.Name == cmd.GetName() })
		// The name Postgres gave a constraint is not known.
		if len(parents) == 0 && !table.checks[cmd.GetName()] {
			h.every()
		}
		delete(table.checks, cmd.GetName())
	}
	for _, parent := range parents {
		h.on(parent)
	}
}

// drop follows DROP of tables, indexes, triggers and functions. Another kind, and CASCADE,
// change every table.
func (h *history) drop(stmt *pg.DropStmt) bool {
	changed := false
	if stmt.GetBehavior() == pg.DropBehavior_DROP_CASCADE {
		changed = h.every()
	}
	for _, node := range stmt.GetObjects() {
		parts := names(node.GetList().GetItems())
		if stmt.GetRemoveType() == pg.ObjectType_OBJECT_FUNCTION {
			parts = names(node.GetObjectWithArgs().GetObjname())
		}
		if h.dropsTemporary(stmt.GetRemoveType(), parts) {
			continue
		}
		changed = h.dropObject(stmt.GetRemoveType(), parts) || changed
	}
	return changed
}

// dropsTemporary reports whether the object of a DROP is a temporary table or view, or a
// trigger of one, and forgets the dropped one.
func (h *history) dropsTemporary(kind pg.ObjectType, parts []string) bool {
	switch kind {
	case pg.ObjectType_OBJECT_TRIGGER:
		// The list is the table and the trigger.
		return len(parts) > 1 && h.temp[parts[len(parts)-2]]
	case pg.ObjectType_OBJECT_TABLE, pg.ObjectType_OBJECT_VIEW:
		if len(parts) == 1 && h.temp[parts[0]] || len(parts) > 1 && parts[0] == "pg_temp" {
			delete(h.temp, parts[len(parts)-1])
			return true
		}
	}
	return false
}

func (h *history) dropObject(kind pg.ObjectType, parts []string) bool {
	name := qualifiedName(parts)
	switch kind {
	case pg.ObjectType_OBJECT_TABLE:
		h.on(name)
		table := h.tables[name]
		if table == nil {
			return true
		}
		for _, parent := range h.parents(name, func(ForeignKey) bool { return true }) {
			h.on(parent)
		}
		if table.untracked {
			h.every()
		}
		table.live = false
		maps.DeleteFunc(h.indexes, func(_, owner string) bool { return owner == name })
		return true
	case pg.ObjectType_OBJECT_INDEX:
		owner := h.indexes[name]
		delete(h.indexes, name)
		return h.on(owner)
	case pg.ObjectType_OBJECT_TRIGGER:
		// The list is the table and the trigger.
		return h.on(qualifiedName(parts[:len(parts)-1]))
	case pg.ObjectType_OBJECT_FUNCTION:
		function := functionName(parts)
		if f := h.functions[function]; f != nil && !f.overloaded {
			delete(h.functions, function)
		} else if f != nil {
			f.unknown = true
		}
	}
	return h.every()
}

// rename follows RENAME. Of a column, a constraint, a trigger and an index it changes one
// table; anything else changes every table.
func (h *history) rename(stmt *pg.RenameStmt) bool {
	rel := stmt.GetRelation()
	if rel != nil && h.temporary(rel) {
		return false
	}
	name, _ := tableName(rel)
	old, renamed := stmt.GetSubname(), stmt.GetNewname()
	switch stmt.GetRenameType() {
	case pg.ObjectType_OBJECT_COLUMN, pg.ObjectType_OBJECT_TRIGGER:
		return h.on(name)
	case pg.ObjectType_OBJECT_TABCONSTRAINT:
		h.on(name)
		if table := h.tables[name]; table != nil && table.checks[old] {
			delete(table.checks, old)
			table.checks[renamed] = true
		}
		if h.indexes[old] == name {
			delete(h.indexes, old)
			h.indexes[renamed] = name
		}
		return true
	case pg.ObjectType_OBJECT_INDEX:
		owner := h.indexes[name]
		delete(h.indexes, name)
		h.indexes[renamed] = owner
		return h.on(owner)
	case pg.ObjectType_OBJECT_TABLE:
		h.on(name)
		if table := h.tables[name]; table != nil {
			delete(h.tables, name)
			h.tables[renamed] = table
			h.other(name)
		} else {
			h.other(renamed) // a view renamed with ALTER TABLE
		}
		for index, owner := range h.indexes {
			if owner == name {
				h.indexes[index] = renamed
			}
		}
	case pg.ObjectType_OBJECT_VIEW, pg.ObjectType_OBJECT_MATVIEW:
		h.other(renamed)
	case pg.ObjectType_OBJECT_FUNCTION, pg.ObjectType_OBJECT_PROCEDURE, pg.ObjectType_OBJECT_ROUTINE:
		delete(h.functions, functionName(names(stmt.GetObject().GetObjectWithArgs().GetObjname())))
		h.functions[strings.ToLower(renamed)] = &hashedFunction{unknown: true}
	}
	return h.every()
}
