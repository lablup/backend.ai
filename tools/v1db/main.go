// Command v1db makes a v1 database of a test: the manager schema of 26.10.3 and the rows of the
// areas, in an empty database. README.md says how the schema files are made.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "v1db:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer, now time.Time) error {
	flags := flag.NewFlagSet("v1db", flag.ContinueOnError)
	kind := flags.String("schema", "", "schema to make: fresh (new install) or upgraded (from 26.4)")
	url := flags.String("database-url", "", "URL of an empty database")
	dir := flags.String("schema-dir", "tools/v1db/schema", "directory of the schema files")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *url == "" {
		return fmt.Errorf("-database-url is required")
	}
	schema, err := parseSchema(*kind)
	if err != nil {
		return err
	}
	ddl, err := readSchema(os.DirFS(*dir), schema)
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, *url)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	n, err := load(ctx, conn, target{schema: schema, ddl: ddl, areas: areas(), now: now})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "made the %s schema and added %d rows\n", schema, n)
	return err
}

// schemaKind is which of the schema files a database is made of.
type schemaKind string

const (
	// freshSchema is a database that 26.10.3 installed.
	freshSchema schemaKind = "fresh"
	// upgradedSchema is a database that 26.4 installed and alembic upgraded to 26.10.3.
	upgradedSchema schemaKind = "upgraded"
)

func parseSchema(s string) (schemaKind, error) {
	switch k := schemaKind(s); k {
	case freshSchema, upgradedSchema:
		return k, nil
	default:
		return "", fmt.Errorf("-schema must be %s or %s, not %q", freshSchema, upgradedSchema, s)
	}
}

// readSchema reads the statements of the schema file of kind in the root of dir.
func readSchema(dir fs.FS, kind schemaKind) (string, error) {
	b, err := fs.ReadFile(dir, string(kind)+".sql")
	if err != nil {
		return "", fmt.Errorf("read the schema file: %w", err)
	}
	return string(b), nil
}
