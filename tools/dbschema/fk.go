package main

import (
	"io/fs"
	"slices"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// foreignKey is a column that refers to a column of another table. Name is the name of its
// constraint, empty for an inline REFERENCES.
type foreignKey struct {
	Table, Column       string
	RefTable, RefColumn string
	Name                string
}

// constraints is what the migrations say about the foreign keys and the nullability of a
// column. It follows CREATE TABLE, DROP TABLE and ALTER TABLE (ADD and DROP COLUMN, ADD and
// DROP CONSTRAINT, ALTER COLUMN SET and DROP NOT NULL, RENAME of a table, a column and a
// constraint).
type constraints struct {
	foreignKeys []foreignKey
	notNull     map[string]map[string]bool // table -> column -> NOT NULL
}

// parseConstraints applies the Up section of every `*.sql` file of fsys, in name order.
func parseConstraints(fsys fs.FS) (*constraints, error) {
	c := &constraints{notNull: map[string]map[string]bool{}}
	err := upStatements(fsys, func(stmt *pg.Node) error {
		c.apply(stmt)
		return nil
	})
	return c, err
}

func (c *constraints) apply(stmt *pg.Node) {
	switch s := stmt.GetNode().(type) {
	case *pg.Node_DropStmt:
		if s.DropStmt.GetRemoveType() == pg.ObjectType_OBJECT_TABLE {
			for _, object := range s.DropStmt.GetObjects() {
				c.dropTable(qualifiedName(names(object.GetList().GetItems())))
			}
		}
	case *pg.Node_RenameStmt:
		c.rename(s.RenameStmt)
	case *pg.Node_CreateStmt:
		table, ok := tableName(s.CreateStmt.GetRelation())
		if !ok || s.CreateStmt.GetPartbound() != nil || s.CreateStmt.GetOfTypename() != nil {
			return
		}
		c.notNull[table] = map[string]bool{}
		for _, elem := range s.CreateStmt.GetTableElts() {
			if def := elem.GetColumnDef(); def != nil {
				c.column(table, def)
			} else {
				c.constraint(table, elem.GetConstraint())
			}
		}
	case *pg.Node_AlterTableStmt:
		table, ok := tableName(s.AlterTableStmt.GetRelation())
		if !ok || c.notNull[table] == nil {
			return
		}
		for _, node := range s.AlterTableStmt.GetCmds() {
			cmd := node.GetAlterTableCmd()
			switch cmd.GetSubtype() {
			case pg.AlterTableType_AT_SetNotNull:
				c.notNull[table][cmd.GetName()] = true
			case pg.AlterTableType_AT_DropNotNull:
				c.notNull[table][cmd.GetName()] = false
			case pg.AlterTableType_AT_AddColumn:
				c.column(table, cmd.GetDef().GetColumnDef())
			case pg.AlterTableType_AT_AddConstraint:
				c.constraint(table, cmd.GetDef().GetConstraint())
			case pg.AlterTableType_AT_DropConstraint:
				c.dropConstraint(table, cmd.GetName())
			case pg.AlterTableType_AT_DropColumn:
				c.dropColumn(table, cmd.GetName())
			}
		}
	}
}

// dropTable removes the table and the foreign keys of and to it.
func (c *constraints) dropTable(table string) {
	delete(c.notNull, table)
	c.foreignKeys = slices.DeleteFunc(c.foreignKeys, func(fk foreignKey) bool {
		return fk.Table == table || fk.RefTable == table
	})
}

// dropConstraint removes the foreign key constraint name of the table.
func (c *constraints) dropConstraint(table, name string) {
	c.foreignKeys = slices.DeleteFunc(c.foreignKeys, func(fk foreignKey) bool {
		return fk.Table == table && fk.Name == name
	})
}

// dropColumn removes the column and the foreign keys of and to it.
func (c *constraints) dropColumn(table, column string) {
	delete(c.notNull[table], column)
	c.foreignKeys = slices.DeleteFunc(c.foreignKeys, func(fk foreignKey) bool {
		return fk.Table == table && fk.Column == column || fk.RefTable == table && fk.RefColumn == column
	})
}

// rename follows RENAME of a table, a column and a table constraint.
func (c *constraints) rename(stmt *pg.RenameStmt) {
	table, ok := tableName(stmt.GetRelation())
	if !ok {
		return
	}
	old, renamed := stmt.GetSubname(), stmt.GetNewname()
	switch stmt.GetRenameType() {
	case pg.ObjectType_OBJECT_TABLE:
		c.notNull[renamed] = c.notNull[table]
		delete(c.notNull, table)
		for i := range c.foreignKeys {
			if c.foreignKeys[i].Table == table {
				c.foreignKeys[i].Table = renamed
			}
			if c.foreignKeys[i].RefTable == table {
				c.foreignKeys[i].RefTable = renamed
			}
		}
	case pg.ObjectType_OBJECT_COLUMN:
		if nn, exists := c.notNull[table][old]; exists {
			delete(c.notNull[table], old)
			c.notNull[table][renamed] = nn
		}
		for i := range c.foreignKeys {
			if c.foreignKeys[i].Table == table && c.foreignKeys[i].Column == old {
				c.foreignKeys[i].Column = renamed
			}
			if c.foreignKeys[i].RefTable == table && c.foreignKeys[i].RefColumn == old {
				c.foreignKeys[i].RefColumn = renamed
			}
		}
	case pg.ObjectType_OBJECT_TABCONSTRAINT:
		for i := range c.foreignKeys {
			if c.foreignKeys[i].Table == table && c.foreignKeys[i].Name == old {
				c.foreignKeys[i].Name = renamed
			}
		}
	}
}

// column reads a column definition: its NOT NULL and PRIMARY KEY, and its inline REFERENCES.
func (c *constraints) column(table string, def *pg.ColumnDef) {
	col := def.GetColname()
	c.notNull[table][col] = false
	for _, node := range def.GetConstraints() {
		con := node.GetConstraint()
		switch con.GetContype() {
		case pg.ConstrType_CONSTR_NOTNULL, pg.ConstrType_CONSTR_PRIMARY:
			c.notNull[table][col] = true
		case pg.ConstrType_CONSTR_FOREIGN:
			c.references(table, []string{col}, con)
		}
	}
}

// constraint reads a table constraint: FOREIGN KEY and PRIMARY KEY.
func (c *constraints) constraint(table string, con *pg.Constraint) {
	switch con.GetContype() {
	case pg.ConstrType_CONSTR_FOREIGN:
		c.references(table, names(con.GetFkAttrs()), con)
	case pg.ConstrType_CONSTR_PRIMARY:
		for _, col := range names(con.GetKeys()) {
			c.notNull[table][col] = true
		}
	}
}

// references records the foreign keys of columns to the columns the constraint lists. A
// REFERENCES without a column list, and one with a count of columns that differs, is not recorded.
func (c *constraints) references(table string, cols []string, con *pg.Constraint) {
	refTable, ok := tableName(con.GetPktable())
	refs := names(con.GetPkAttrs())
	if !ok || len(cols) != len(refs) {
		return
	}
	for i, col := range cols {
		c.foreignKeys = append(c.foreignKeys, foreignKey{table, col, refTable, refs[i], con.GetConname()})
	}
}
