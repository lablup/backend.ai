package migration

import (
	"io/fs"
	"slices"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// ForeignKey is a column that refers to a column of another table. Name is the name of its
// constraint, empty for an inline REFERENCES.
type ForeignKey struct {
	Table, Column       string
	RefTable, RefColumn string
	Name                string
}

// Constraints is what the migrations say about the foreign keys and the nullability of a
// column. It follows CREATE TABLE, DROP TABLE and ALTER TABLE (ADD and DROP COLUMN, ADD and
// DROP CONSTRAINT, ALTER COLUMN SET and DROP NOT NULL, RENAME of a table, a column and a
// constraint).
type Constraints struct {
	ForeignKeys []ForeignKey
	NotNull     map[string]map[string]bool // table -> column -> NOT NULL
}

// ParseConstraints applies the Up section of every `*.sql` file of fsys, in name order.
func ParseConstraints(fsys fs.FS) (*Constraints, error) {
	c := &Constraints{NotNull: map[string]map[string]bool{}}
	err := upStatements(fsys, func(stmt *pg.Node) error {
		c.apply(stmt)
		return nil
	})
	return c, err
}

func (c *Constraints) apply(stmt *pg.Node) {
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
		c.NotNull[table] = map[string]bool{}
		for _, elem := range s.CreateStmt.GetTableElts() {
			if def := elem.GetColumnDef(); def != nil {
				c.column(table, def)
			} else {
				c.constraint(table, elem.GetConstraint())
			}
		}
	case *pg.Node_AlterTableStmt:
		table, ok := tableName(s.AlterTableStmt.GetRelation())
		if !ok || c.NotNull[table] == nil {
			return
		}
		for _, node := range s.AlterTableStmt.GetCmds() {
			cmd := node.GetAlterTableCmd()
			switch cmd.GetSubtype() {
			case pg.AlterTableType_AT_SetNotNull:
				c.NotNull[table][cmd.GetName()] = true
			case pg.AlterTableType_AT_DropNotNull:
				c.NotNull[table][cmd.GetName()] = false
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
func (c *Constraints) dropTable(table string) {
	delete(c.NotNull, table)
	c.ForeignKeys = slices.DeleteFunc(c.ForeignKeys, func(fk ForeignKey) bool {
		return fk.Table == table || fk.RefTable == table
	})
}

// dropConstraint removes the foreign key constraint name of the table.
func (c *Constraints) dropConstraint(table, name string) {
	c.ForeignKeys = slices.DeleteFunc(c.ForeignKeys, func(fk ForeignKey) bool {
		return fk.Table == table && fk.Name == name
	})
}

// dropColumn removes the column and the foreign keys of and to it.
func (c *Constraints) dropColumn(table, column string) {
	delete(c.NotNull[table], column)
	c.ForeignKeys = slices.DeleteFunc(c.ForeignKeys, func(fk ForeignKey) bool {
		return fk.Table == table && fk.Column == column || fk.RefTable == table && fk.RefColumn == column
	})
}

// rename follows RENAME of a table, a column and a table constraint.
func (c *Constraints) rename(stmt *pg.RenameStmt) {
	table, ok := tableName(stmt.GetRelation())
	if !ok {
		return
	}
	old, renamed := stmt.GetSubname(), stmt.GetNewname()
	switch stmt.GetRenameType() {
	case pg.ObjectType_OBJECT_TABLE:
		c.NotNull[renamed] = c.NotNull[table]
		delete(c.NotNull, table)
		for i := range c.ForeignKeys {
			if c.ForeignKeys[i].Table == table {
				c.ForeignKeys[i].Table = renamed
			}
			if c.ForeignKeys[i].RefTable == table {
				c.ForeignKeys[i].RefTable = renamed
			}
		}
	case pg.ObjectType_OBJECT_COLUMN:
		if nn, exists := c.NotNull[table][old]; exists {
			delete(c.NotNull[table], old)
			c.NotNull[table][renamed] = nn
		}
		for i := range c.ForeignKeys {
			if c.ForeignKeys[i].Table == table && c.ForeignKeys[i].Column == old {
				c.ForeignKeys[i].Column = renamed
			}
			if c.ForeignKeys[i].RefTable == table && c.ForeignKeys[i].RefColumn == old {
				c.ForeignKeys[i].RefColumn = renamed
			}
		}
	case pg.ObjectType_OBJECT_TABCONSTRAINT:
		for i := range c.ForeignKeys {
			if c.ForeignKeys[i].Table == table && c.ForeignKeys[i].Name == old {
				c.ForeignKeys[i].Name = renamed
			}
		}
	}
}

// column reads a column definition: its NOT NULL and PRIMARY KEY, and its inline REFERENCES.
func (c *Constraints) column(table string, def *pg.ColumnDef) {
	col := def.GetColname()
	c.NotNull[table][col] = false
	for _, node := range def.GetConstraints() {
		con := node.GetConstraint()
		switch con.GetContype() {
		case pg.ConstrType_CONSTR_NOTNULL, pg.ConstrType_CONSTR_PRIMARY:
			c.NotNull[table][col] = true
		case pg.ConstrType_CONSTR_FOREIGN:
			c.references(table, []string{col}, con)
		}
	}
}

// constraint reads a table constraint: FOREIGN KEY and PRIMARY KEY.
func (c *Constraints) constraint(table string, con *pg.Constraint) {
	switch con.GetContype() {
	case pg.ConstrType_CONSTR_FOREIGN:
		c.references(table, names(con.GetFkAttrs()), con)
	case pg.ConstrType_CONSTR_PRIMARY:
		for _, col := range names(con.GetKeys()) {
			c.NotNull[table][col] = true
		}
	}
}

// references records the foreign keys of columns to the columns the constraint lists. A
// REFERENCES without a column list, and one with a count of columns that differs, is not recorded.
func (c *Constraints) references(table string, cols []string, con *pg.Constraint) {
	refTable, ok := tableName(con.GetPktable())
	refs := names(con.GetPkAttrs())
	if !ok || len(cols) != len(refs) {
		return
	}
	for i, col := range cols {
		c.ForeignKeys = append(c.ForeignKeys, ForeignKey{table, col, refTable, refs[i], con.GetConname()})
	}
}
