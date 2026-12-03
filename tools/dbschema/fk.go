package main

import (
	"io/fs"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// foreignKey is a column that refers to a column of another table.
type foreignKey struct {
	Table, Column       string
	RefTable, RefColumn string
}

// constraints is what the migrations say about the foreign keys and the nullability of a
// column. It follows CREATE TABLE and ALTER TABLE (ADD COLUMN, ADD CONSTRAINT, ALTER COLUMN
// SET and DROP NOT NULL) and ignores a rename and a drop of a column or a table, so it is
// read next to `tables`, not instead of it.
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
		c.foreignKeys = append(c.foreignKeys, foreignKey{table, col, refTable, refs[i]})
	}
}
