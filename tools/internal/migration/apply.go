package migration

import (
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// apply adds the statement to the objects it belongs to. It reports false for a statement
// that is not part of the schema.
func (h *history) apply(node *pg.Node, s *statement) bool {
	// A call of a function that may run DDL changes every table.
	ran := h.callsDDL(s.refs.functions, map[string]bool{})
	applied := false
	fn := node.GetCreateFunctionStmt()
	if fn != nil {
		h.routines[qualifiedName(names(fn.GetFuncname()))] = functionRoutine(fn, s.src)
	}
	switch {
	// The body of a temporary function counts where it is called.
	case fn != nil && strings.HasPrefix(qualifiedName(names(fn.GetFuncname())), "pg_temp."):
	case h.harmless(node):
	case node.GetDoStmt() != nil:
		ran = ran || h.runsDDL(doRoutine(node.GetDoStmt()), map[string]bool{})
	default:
		applied = h.ddl(node, s)
	}
	return ran && h.every(s) || applied
}

// ddl applies a statement that changes the schema.
func (h *history) ddl(node *pg.Node, s *statement) bool {
	switch n := node.GetNode().(type) {
	case *pg.Node_CreateStmt:
		return h.createTable(n.CreateStmt, s)
	case *pg.Node_ViewStmt:
		return h.createView(n.ViewStmt, s)
	case *pg.Node_AlterTableStmt:
		return h.alterTable(n.AlterTableStmt, s)
	case *pg.Node_IndexStmt:
		return h.createIndex(n.IndexStmt, s)
	case *pg.Node_CreateTrigStmt:
		return h.createTrigger(n.CreateTrigStmt, s)
	case *pg.Node_CreateFunctionStmt:
		return h.createFunction(n.CreateFunctionStmt, s)
	case *pg.Node_AlterFunctionStmt:
		return h.named(objectID{kindFunction, qualifiedName(names(n.AlterFunctionStmt.GetFunc().GetObjname()))}, s)
	case *pg.Node_CreateEnumStmt:
		return h.create(objectID{kindType, qualifiedName(names(n.CreateEnumStmt.GetTypeName()))}, s)
	case *pg.Node_AlterEnumStmt:
		return h.named(objectID{kindType, qualifiedName(names(n.AlterEnumStmt.GetTypeName()))}, s)
	case *pg.Node_CompositeTypeStmt:
		return h.create(objectID{kindType, n.CompositeTypeStmt.GetTypevar().GetRelname()}, s)
	case *pg.Node_CreateDomainStmt:
		return h.create(objectID{kindType, qualifiedName(names(n.CreateDomainStmt.GetDomainname()))}, s)
	case *pg.Node_AlterDomainStmt:
		return h.named(objectID{kindType, qualifiedName(names(n.AlterDomainStmt.GetTypeName()))}, s)
	case *pg.Node_CreateSeqStmt:
		return h.create(objectID{kindSequence, n.CreateSeqStmt.GetSequence().GetRelname()}, s)
	case *pg.Node_AlterSeqStmt:
		return h.alterSequence(n.AlterSeqStmt, s)
	case *pg.Node_DropStmt:
		return h.drop(n.DropStmt, s)
	case *pg.Node_RenameStmt:
		return h.rename(n.RenameStmt, s)
	case *pg.Node_CommentStmt:
		return h.comment(n.CommentStmt, s)
	case *pg.Node_GrantStmt:
		return h.referenced(s) || h.every(s)
	}
	return h.every(s)
}

// create adds a new object.
func (h *history) create(id objectID, s *statement) bool {
	h.add(id, s)
	h.depend(id, s)
	h.get(id).live = true
	return true
}

// named adds the statement to an object that exists, or to every table.
func (h *history) named(id objectID, s *statement) bool {
	if !h.exists(id) {
		return h.every(s)
	}
	h.add(id, s)
	h.depend(id, s)
	return true
}

func (h *history) createTable(stmt *pg.CreateStmt, s *statement) bool {
	name, ok := tableName(stmt.GetRelation())
	if !ok {
		return h.every(s)
	}
	// A partition and a typed table have no column list: they are not a table of their own.
	if stmt.GetPartbound() != nil || stmt.GetOfTypename() != nil {
		return h.referencedExcept(name, s) || h.every(s)
	}
	if len(stmt.GetInhRelations()) > 0 {
		return h.unsupported("INHERITS")
	}
	id := objectID{kindTable, name}
	h.create(id, s)
	for _, ref := range s.refs.relations {
		if parent, ok := tableName(ref); ok && parent != name && h.exists(objectID{kindTable, parent}) {
			h.add(objectID{kindTable, parent}, s)
		}
	}
	for _, elem := range stmt.GetTableElts() {
		if def := elem.GetColumnDef(); def != nil {
			h.column(name, def)
		} else {
			h.constraint(name, elem.GetConstraint(), nil)
		}
	}
	return true
}

// referencedExcept adds the statement to the known tables it refers to besides name.
func (h *history) referencedExcept(name string, s *statement) bool {
	found := false
	for _, rel := range s.refs.relations {
		if rel.GetRelname() != name && h.relation(rel, s) {
			found = true
		}
	}
	return found
}

func (h *history) column(table string, def *pg.ColumnDef) {
	for _, node := range def.GetConstraints() {
		h.constraint(table, node.GetConstraint(), []string{def.GetColname()})
	}
}

// constraint records a constraint of the table. columns is the column of an inline constraint.
func (h *history) constraint(table string, con *pg.Constraint, columns []string) {
	o := h.get(objectID{kindTable, table})
	name := con.GetConname()
	switch con.GetContype() {
	case pg.ConstrType_CONSTR_FOREIGN:
		if len(columns) == 0 {
			columns = names(con.GetFkAttrs())
		}
		if parent, ok := tableName(con.GetPktable()); ok {
			o.fks = append(o.fks, foreignKey{name, columns, parent})
		}
		return
	case pg.ConstrType_CONSTR_PRIMARY, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_EXCLUSION:
		if name != "" {
			h.indexes[name] = table
		}
	}
	if name != "" {
		o.checks[name] = true
	}
}

func (h *history) createView(stmt *pg.ViewStmt, s *statement) bool {
	id := objectID{kindView, stmt.GetView().GetRelname()}
	h.create(id, s)
	for _, ref := range s.refs.relations {
		if name, ok := tableName(ref); ok && name != id.name {
			h.get(id).mentions[name] = true
		}
	}
	return true
}

func (h *history) alterTable(stmt *pg.AlterTableStmt, s *statement) bool {
	rel := stmt.GetRelation()
	name, _ := tableName(rel)
	if !h.exists(objectID{kindTable, name}) {
		return h.relation(rel, s) || h.every(s)
	}
	for _, node := range stmt.GetCmds() {
		h.alterCommand(name, node.GetAlterTableCmd(), s)
	}
	if !h.referenced(s) {
		return h.every(s)
	}
	return true
}

// alterCommand follows the foreign keys of an ALTER TABLE command.
func (h *history) alterCommand(table string, cmd *pg.AlterTableCmd, s *statement) {
	switch cmd.GetSubtype() {
	case pg.AlterTableType_AT_AddColumn:
		h.column(table, cmd.GetDef().GetColumnDef())
	case pg.AlterTableType_AT_AddConstraint:
		h.constraint(table, cmd.GetDef().GetConstraint(), nil)
	case pg.AlterTableType_AT_AddInherit:
		h.unsupported("INHERIT")
	case pg.AlterTableType_AT_DropConstraint:
		h.dropConstraint(table, cmd.GetName(), s)
		if cmd.GetBehavior() == pg.DropBehavior_DROP_CASCADE {
			h.cascade(table, s)
		}
	case pg.AlterTableType_AT_DropColumn:
		h.removeKeys(table, s, func(fk foreignKey) bool { return slices.Contains(fk.columns, cmd.GetName()) })
		if cmd.GetBehavior() == pg.DropBehavior_DROP_CASCADE {
			h.cascade(table, s)
		}
	}
}

// dropConstraint follows DROP CONSTRAINT. A name that no statement gave may be the one
// Postgres gave a foreign key, so every parent of the table changes.
func (h *history) dropConstraint(table, name string, s *statement) {
	o := h.get(objectID{kindTable, table})
	if o.checks[name] {
		delete(o.checks, name)
		return
	}
	if slices.ContainsFunc(o.fks, func(fk foreignKey) bool { return fk.name == name }) {
		h.removeKeys(table, s, func(fk foreignKey) bool { return fk.name == name })
		return
	}
	for _, fk := range o.fks {
		h.add(objectID{kindTable, fk.parent}, s)
	}
}

func (h *history) createIndex(stmt *pg.IndexStmt, s *statement) bool {
	rel := stmt.GetRelation()
	name, _ := tableName(rel)
	if !h.relation(rel, s) {
		return h.every(s)
	}
	if index := stmt.GetIdxname(); index != "" {
		h.indexes[index] = name
	}
	return true
}

// createTrigger records the function of a trigger on a table. A trigger on anything else
// changes every table.
func (h *history) createTrigger(stmt *pg.CreateTrigStmt, s *statement) bool {
	name, _ := tableName(stmt.GetRelation())
	table := objectID{kindTable, name}
	if !h.exists(table) {
		return h.every(s)
	}
	h.add(table, s)
	h.depend(table, s)
	function := objectID{kindFunction, qualifiedName(names(stmt.GetFuncname()))}
	if h.objects[function] != nil {
		h.get(table).uses[function] = true
	}
	return true
}

func (h *history) createFunction(stmt *pg.CreateFunctionStmt, s *statement) bool {
	name := qualifiedName(names(stmt.GetFuncname()))
	r := h.routines[name]
	id := objectID{kindFunction, name}
	signature := argumentTypes(stmt)
	if h.exists(id) && h.get(id).signature != signature {
		return h.unsupported("an overloaded function")
	}
	body, err := tokens(r.body)
	if err != nil {
		return h.unsupported("this function body")
	}
	h.create(id, s)
	o := h.get(id)
	o.signature = signature
	for _, word := range slices.Concat(identifiers(s.toks), identifiers(body)) {
		o.mentions[word] = true
	}
	o.unknown = o.unknown || isWord(body, "execute") || r.language != "sql" && r.language != "plpgsql"
	return true
}

func (h *history) alterSequence(stmt *pg.AlterSeqStmt, s *statement) bool {
	id := objectID{kindSequence, stmt.GetSequence().GetRelname()}
	if !h.exists(id) {
		return h.every(s)
	}
	h.add(id, s)
	for _, option := range stmt.GetOptions() {
		def := option.GetDefElem()
		owner := names(def.GetArg().GetList().GetItems())
		if def.GetDefname() != "owned_by" || len(owner) < 2 {
			continue
		}
		table := objectID{kindTable, qualifiedName(owner[:len(owner)-1])}
		if h.exists(table) {
			h.get(table).uses[id] = true
		}
	}
	return true
}

// comment adds COMMENT ON to the object it is on.
func (h *history) comment(stmt *pg.CommentStmt, s *statement) bool {
	parts := names(stmt.GetObject().GetList().GetItems())
	switch stmt.GetObjtype() {
	case pg.ObjectType_OBJECT_TABLE:
		return h.named(objectID{kindTable, qualifiedName(parts)}, s)
	case pg.ObjectType_OBJECT_COLUMN, pg.ObjectType_OBJECT_TABCONSTRAINT:
		if len(parts) > 1 {
			return h.named(objectID{kindTable, qualifiedName(parts[:len(parts)-1])}, s)
		}
	case pg.ObjectType_OBJECT_INDEX:
		if table, ok := h.indexes[qualifiedName(parts)]; ok {
			return h.named(objectID{kindTable, table}, s)
		}
	}
	return h.every(s)
}
