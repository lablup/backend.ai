package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// area is the rows of one area of the data, in one file named after it.
type area struct {
	name string
	rows []row
}

// row is one row of a v1 table and what the migrations make of it.
type row struct {
	// name is unique in the area.
	name   string
	table  string
	values values
	// only is the schema the row is added to, or empty for both.
	only schemaKind
	want []want
}

// values is column name → value.
type values map[string]any

// want is what one row of a v2 table is after the migrations. key finds the row; exactly one row
// must match it, or none when gone says why the row does not exist.
type want struct {
	table  string
	key    values
	values values
	gone   string
}

// areas lists the areas in the order their rows are added: a row comes after the rows it refers to.
func areas() []area {
	return []area{
		resourcePolicyArea(),
		domainArea(),
	}
}

type target struct {
	schema schemaKind
	ddl    string
	areas  []area
}

// load makes the schema of t and adds the rows of its areas in one transaction, and returns the
// number of rows. A database that has a table is left as it is and rejected.
func load(ctx context.Context, conn *pgx.Conn, t target) (int, error) {
	var n int
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := checkEmpty(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, t.ddl); err != nil {
			return fmt.Errorf("make the schema: %w", err)
		}
		for _, a := range t.areas {
			for _, r := range a.rows {
				if r.only != "" && r.only != t.schema {
					continue
				}
				if err := insert(ctx, tx, r); err != nil {
					return fmt.Errorf("add the row %q of the area %s: %w", r.name, a.name, err)
				}
				n++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

func checkEmpty(ctx context.Context, tx pgx.Tx) error {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND n.nspname NOT IN ('pg_catalog', 'information_schema')
  AND n.nspname NOT LIKE 'pg\_%'`).Scan(&n)
	if err != nil {
		return fmt.Errorf("count the tables: %w", err)
	}
	if n > 0 {
		return fmt.Errorf("the database has %d tables or views: give an empty database", n)
	}
	return nil
}

// insert adds r. The table is in the public schema: the schema file empties search_path.
func insert(ctx context.Context, tx pgx.Tx, r row) error {
	columns := slices.Sorted(maps.Keys(r.values))
	names := make([]string, len(columns))
	params := make([]string, len(columns))
	args := make([]any, len(columns))
	for i, c := range columns {
		names[i] = pgx.Identifier{c}.Sanitize()
		params[i] = fmt.Sprintf("$%d", i+1)
		args[i] = r.values[c]
	}
	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", pgx.Identifier{"public", r.table}.Sanitize(),
		strings.Join(names, ", "), strings.Join(params, ", "))
	_, err := tx.Exec(ctx, query, args...)
	return err
}
