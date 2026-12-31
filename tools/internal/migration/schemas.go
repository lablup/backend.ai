package migration

import pg "github.com/pganalyze/pg_query_go/v6"

// foreignSchema returns the schema other than public and pg_temp in which the statement makes
// or changes a table, view or function, or "" when there is none.
func foreignSchema(node *pg.Node) string {
	for _, schema := range changedSchemas(node) {
		if schema != "" && schema != "public" && schema != "pg_temp" {
			return schema
		}
	}
	return ""
}

// changedSchemas returns the schemas written on the objects the statement makes or changes.
func changedSchemas(node *pg.Node) []string {
	switch n := node.GetNode().(type) {
	case *pg.Node_CreateStmt:
		return []string{n.CreateStmt.GetRelation().GetSchemaname()}
	case *pg.Node_CreateTableAsStmt:
		return []string{n.CreateTableAsStmt.GetInto().GetRel().GetSchemaname()}
	case *pg.Node_SelectStmt:
		leftmost := n.SelectStmt
		for leftmost.GetLarg() != nil {
			leftmost = leftmost.GetLarg()
		}
		return []string{leftmost.GetIntoClause().GetRel().GetSchemaname()}
	case *pg.Node_ViewStmt:
		return []string{n.ViewStmt.GetView().GetSchemaname()}
	case *pg.Node_AlterTableStmt:
		return []string{n.AlterTableStmt.GetRelation().GetSchemaname()}
	case *pg.Node_IndexStmt:
		return []string{n.IndexStmt.GetRelation().GetSchemaname()}
	case *pg.Node_CreateTrigStmt:
		return []string{n.CreateTrigStmt.GetRelation().GetSchemaname()}
	case *pg.Node_CreateFunctionStmt:
		return []string{schemaOf(names(n.CreateFunctionStmt.GetFuncname()))}
	case *pg.Node_AlterFunctionStmt:
		return []string{schemaOf(names(n.AlterFunctionStmt.GetFunc().GetObjname()))}
	case *pg.Node_AlterObjectSchemaStmt:
		return []string{n.AlterObjectSchemaStmt.GetRelation().GetSchemaname(), n.AlterObjectSchemaStmt.GetNewschema()}
	case *pg.Node_RenameStmt:
		return []string{
			n.RenameStmt.GetRelation().GetSchemaname(),
			schemaOf(names(n.RenameStmt.GetObject().GetObjectWithArgs().GetObjname())),
		}
	case *pg.Node_DropStmt:
		return droppedSchemas(n.DropStmt)
	}
	return nil
}

func droppedSchemas(stmt *pg.DropStmt) []string {
	var out []string
	for _, node := range stmt.GetObjects() {
		parts := names(node.GetList().GetItems())
		switch stmt.GetRemoveType() {
		case pg.ObjectType_OBJECT_TABLE, pg.ObjectType_OBJECT_VIEW, pg.ObjectType_OBJECT_MATVIEW, pg.ObjectType_OBJECT_INDEX:
			out = append(out, schemaOf(parts))
		case pg.ObjectType_OBJECT_TRIGGER:
			// The list is the table and the trigger.
			out = append(out, schemaOf(parts[:max(len(parts)-1, 0)]))
		case pg.ObjectType_OBJECT_FUNCTION, pg.ObjectType_OBJECT_PROCEDURE, pg.ObjectType_OBJECT_ROUTINE:
			out = append(out, schemaOf(names(node.GetObjectWithArgs().GetObjname())))
		}
	}
	return out
}

// schemaOf returns the schema of a qualified name, "" when it has none.
func schemaOf(parts []string) string {
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2]
}
