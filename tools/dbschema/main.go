// Command dbschema generates the table and column name constants of
// internal/store/common/schema from the migration files.
//
// Usage, from the directory of the package that holds the go:generate line:
//
//	go run github.com/lablup/backend.ai/tools/dbschema -migrations <dir> -sqlc <sqlc.yaml> -out <file>
//
// A column constant is a `schema.Col[T]`. T is the go_type of the `column:` override of
// `sqlc.yaml` for the column, or else the Go type of its SQL type (`goTypeOf`).
//
// The tool reads the Up section of every `*.sql` file in name order and follows
// CREATE TABLE, DROP TABLE and ALTER TABLE (ADD, DROP and RENAME COLUMN, RENAME TO).
// The SQL is read with the Postgres parser `go-pgquery`, which needs no cgo and no database.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/lablup/backend.ai/tools/internal/migration"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dbschema:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("dbschema", flag.ContinueOnError)
	dir := fs.String("migrations", "", "directory of the migration files")
	sqlc := fs.String("sqlc", "", "sqlc.yaml that gives the column types")
	out := fs.String("out", "tables.go", "generated file")
	pkg := fs.String("package", "schema", "package name of the generated file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" {
		return fmt.Errorf("-migrations is required")
	}
	tables, err := migration.ParseTables(os.DirFS(*dir))
	if err != nil {
		return err
	}
	var typed typedColumns
	if *sqlc != "" {
		if typed, err = readTypedColumns(*sqlc); err != nil {
			return err
		}
	}
	src, err := render(*pkg, tables, typed)
	if err != nil {
		return err
	}
	return os.WriteFile(*out, src, 0o644)
}
