package migration

import (
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

func (h *history) drop(stmt *pg.DropStmt, s *statement) bool {
	kept := false
	for _, object := range stmt.GetObjects() {
		if h.dropObject(stmt, object, s) {
			kept = true
		}
	}
	return kept
}

// dropObject applies DROP to one object. It reports false for a temporary one.
func (h *history) dropObject(stmt *pg.DropStmt, node *pg.Node, s *statement) bool {
	parts := names(node.GetList().GetItems())
	switch stmt.GetRemoveType() {
	case pg.ObjectType_OBJECT_TYPE:
		parts = names(node.GetTypeName().GetNames())
	case pg.ObjectType_OBJECT_FUNCTION:
		parts = names(node.GetObjectWithArgs().GetObjname())
	}
	name := qualifiedName(parts)
	if strings.HasPrefix(name, "pg_temp.") || h.temp[name] {
		return false
	}
	switch stmt.GetRemoveType() {
	case pg.ObjectType_OBJECT_TABLE:
		return h.dropTable(name, s)
	case pg.ObjectType_OBJECT_INDEX:
		table, ok := h.indexes[name]
		if !ok {
			return h.every(s)
		}
		delete(h.indexes, name)
		h.add(objectID{kindTable, table}, s)
		return true
	case pg.ObjectType_OBJECT_TRIGGER:
		// The list is the table and the trigger.
		if len(parts) < 2 {
			return h.every(s)
		}
		return h.named(objectID{kindTable, qualifiedName(parts[:len(parts)-1])}, s)
	case pg.ObjectType_OBJECT_TYPE:
		return h.remove(objectID{kindType, name}, s)
	case pg.ObjectType_OBJECT_FUNCTION:
		return h.remove(objectID{kindFunction, name}, s)
	case pg.ObjectType_OBJECT_VIEW, pg.ObjectType_OBJECT_MATVIEW:
		return h.remove(objectID{kindView, name}, s)
	case pg.ObjectType_OBJECT_SEQUENCE:
		return h.remove(objectID{kindSequence, name}, s)
	}
	return h.every(s)
}

func (h *history) remove(id objectID, s *statement) bool {
	if !h.named(id, s) {
		return false
	}
	if h.exists(id) {
		h.get(id).live = false
	}
	return true
}

func (h *history) dropTable(name string, s *statement) bool {
	id := objectID{kindTable, name}
	if !h.exists(id) {
		return h.every(s)
	}
	h.add(id, s)
	h.removeKeys(name, s, func(foreignKey) bool { return true })
	h.cascade(name, s)
	for index, table := range h.indexes {
		if table == name {
			delete(h.indexes, index)
		}
	}
	o := h.get(id)
	o.live, o.uses, o.checks = false, map[objectID]bool{}, map[string]bool{}
	return true
}

func (h *history) rename(stmt *pg.RenameStmt, s *statement) bool {
	rel := stmt.GetRelation()
	if rel != nil && h.temporary(rel) {
		return false
	}
	switch stmt.GetRenameType() {
	case pg.ObjectType_OBJECT_TABLE:
		return h.renameTable(stmt, s)
	case pg.ObjectType_OBJECT_COLUMN, pg.ObjectType_OBJECT_TABCONSTRAINT, pg.ObjectType_OBJECT_TRIGGER:
		return h.renamePart(stmt, s)
	case pg.ObjectType_OBJECT_INDEX:
		table, ok := h.indexes[rel.GetRelname()]
		if !ok {
			return h.every(s)
		}
		delete(h.indexes, rel.GetRelname())
		h.indexes[stmt.GetNewname()] = table
		h.add(objectID{kindTable, table}, s)
		return true
	}
	return h.every(s)
}

func (h *history) renameTable(stmt *pg.RenameStmt, s *statement) bool {
	old, ok := tableName(stmt.GetRelation())
	from, to := objectID{kindTable, old}, objectID{kindTable, stmt.GetNewname()}
	if !ok || !h.exists(from) {
		return h.every(s)
	}
	h.add(from, s)
	moved := h.objects[from]
	delete(h.objects, from)
	if dropped := h.objects[to]; dropped != nil {
		moved.stmts = append(dropped.stmts, moved.stmts...)
	}
	h.objects[to] = moved
	h.renamed[old] = to.name
	delete(h.renamed, to.name)
	for index, table := range h.indexes {
		if table == old {
			h.indexes[index] = to.name
		}
	}
	for _, o := range h.objects {
		for i := range o.fks {
			if o.fks[i].parent == old {
				o.fks[i].parent = to.name
			}
		}
	}
	return true
}

// renamePart follows RENAME of a column, a constraint and a trigger of a table.
func (h *history) renamePart(stmt *pg.RenameStmt, s *statement) bool {
	table, ok := tableName(stmt.GetRelation())
	id := objectID{kindTable, table}
	if !ok || !h.exists(id) {
		return h.every(s)
	}
	h.add(id, s)
	o := h.get(id)
	old, renamed := stmt.GetSubname(), stmt.GetNewname()
	switch stmt.GetRenameType() {
	case pg.ObjectType_OBJECT_COLUMN:
		for _, fk := range o.fks {
			for i := range fk.columns {
				if fk.columns[i] == old {
					fk.columns[i] = renamed
				}
			}
		}
	case pg.ObjectType_OBJECT_TABCONSTRAINT:
		for i := range o.fks {
			if o.fks[i].name == old {
				o.fks[i].name = renamed
			}
		}
		if o.checks[old] {
			delete(o.checks, old)
			o.checks[renamed] = true
		}
		if owner, isIndex := h.indexes[old]; isIndex && owner == table {
			delete(h.indexes, old)
			h.indexes[renamed] = table
		}
	}
	return true
}
