package migration

import (
	"fmt"
	"io/fs"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// Tables maps a table name in schema public to its columns and their SQL types. A type is the
// name Postgres gives it, without the schema, the length and the precision (`varchar`,
// `timestamptz`, `int4[]`); an enum type is `enum`.
type Tables map[string]map[string]string

// ParseTables applies the Up section of every `*.sql` file of fsys, in name order.
func ParseTables(fsys fs.FS) (Tables, error) {
	t := Tables{}
	enums := map[string]bool{}
	err := upStatements(fsys, func(stmt *pg.Node) error { return t.apply(stmt, enums) })
	return t, err
}

func (t Tables) apply(stmt *pg.Node, enums map[string]bool) error {
	switch s := stmt.GetNode().(type) {
	case *pg.Node_CreateStmt:
		return t.create(s.CreateStmt, enums)
	case *pg.Node_CreateEnumStmt:
		enums[qualifiedName(names(s.CreateEnumStmt.GetTypeName()))] = true
	case *pg.Node_DropStmt:
		if s.DropStmt.GetRemoveType() == pg.ObjectType_OBJECT_TABLE {
			for _, object := range s.DropStmt.GetObjects() {
				delete(t, qualifiedName(names(object.GetList().GetItems())))
			}
		}
	case *pg.Node_AlterTableStmt:
		if s.AlterTableStmt.GetObjtype() == pg.ObjectType_OBJECT_TABLE {
			return t.alter(s.AlterTableStmt, enums)
		}
	case *pg.Node_RenameStmt:
		return t.rename(s.RenameStmt)
	}
	return nil
}

func (t Tables) create(stmt *pg.CreateStmt, enums map[string]bool) error {
	name, ok := tableName(stmt.GetRelation())
	if !ok || stmt.GetPartbound() != nil || stmt.GetOfTypename() != nil {
		return nil // another schema, PARTITION OF or OF type: no column list
	}
	cols := map[string]string{}
	for _, elem := range stmt.GetTableElts() {
		if def := elem.GetColumnDef(); def != nil {
			cols[def.GetColname()] = columnType(def.GetTypeName(), enums)
		}
	}
	if len(cols) == 0 {
		return fmt.Errorf("table %s has no column", name)
	}
	t[name] = cols
	return nil
}

func (t Tables) alter(stmt *pg.AlterTableStmt, enums map[string]bool) error {
	name, ok := tableName(stmt.GetRelation())
	if !ok {
		return nil
	}
	cols, exists := t[name]
	if !exists {
		return fmt.Errorf("ALTER TABLE of unknown table %s", name)
	}
	for _, node := range stmt.GetCmds() {
		cmd := node.GetAlterTableCmd()
		switch cmd.GetSubtype() {
		case pg.AlterTableType_AT_AddColumn:
			def := cmd.GetDef().GetColumnDef()
			cols[def.GetColname()] = columnType(def.GetTypeName(), enums)
		case pg.AlterTableType_AT_DropColumn:
			delete(cols, cmd.GetName())
		case pg.AlterTableType_AT_AlterColumnType:
			if _, ok := cols[cmd.GetName()]; !ok {
				return fmt.Errorf("ALTER COLUMN of unknown column %s.%s", name, cmd.GetName())
			}
			cols[cmd.GetName()] = columnType(cmd.GetDef().GetColumnDef().GetTypeName(), enums)
		}
	}
	return nil
}

// rename applies RENAME TO and RENAME COLUMN of a table.
func (t Tables) rename(stmt *pg.RenameStmt) error {
	kind := stmt.GetRenameType()
	if kind != pg.ObjectType_OBJECT_TABLE && kind != pg.ObjectType_OBJECT_COLUMN {
		return nil
	}
	name, ok := tableName(stmt.GetRelation())
	if !ok {
		return nil
	}
	cols, exists := t[name]
	if !exists {
		return fmt.Errorf("ALTER TABLE of unknown table %s", name)
	}
	if kind == pg.ObjectType_OBJECT_TABLE {
		delete(t, name)
		t[stmt.GetNewname()] = cols
		return nil
	}
	typ, ok := cols[stmt.GetSubname()]
	if !ok {
		return fmt.Errorf("RENAME of unknown column %s.%s", name, stmt.GetSubname())
	}
	delete(cols, stmt.GetSubname())
	cols[stmt.GetNewname()] = typ
	return nil
}

// columnType returns the type of a column: the name Postgres gives it, `enum` for an enum and
// a `[]` per array dimension.
func columnType(typ *pg.TypeName, enums map[string]bool) string {
	name := qualifiedName(names(typ.GetNames()))
	if enums[name] {
		name = "enum"
	}
	return name + strings.Repeat("[]", len(typ.GetArrayBounds()))
}
