// Package migration reads the tables, the columns and the foreign keys of the migration files
// with the Postgres parser `go-pgquery`, without a database.
package migration

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"
)

// upStatements parses the Up section of every `*.sql` file of fsys, in name order, and calls
// fn with each statement.
func upStatements(fsys fs.FS, fn func(stmt *pg.Node) error) error {
	return upFiles(fsys, func(file upFile) error {
		for _, raw := range file.stmts {
			if err := fn(raw.GetStmt()); err != nil {
				return err
			}
		}
		return nil
	})
}

// upFile is the parsed Up section of a migration file. A statement location is an offset
// into src.
type upFile struct {
	name  string
	src   string
	stmts []*pg.RawStmt
}

// upFiles parses the Up section of every `*.sql` file of fsys, in name order.
func upFiles(fsys fs.FS, fn func(file upFile) error) error {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return err
	}
	slices.Sort(names)
	if len(names) == 0 {
		return fmt.Errorf("no migration file")
	}
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		src := upSection(string(data))
		tree, err := pgquery.Parse(src)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := fn(upFile{name: name, src: src, stmts: tree.GetStmts()}); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// upSection returns the text before the `-- +goose Down` line.
func upSection(src string) string {
	var up strings.Builder
	for line := range strings.SplitSeq(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "-- +goose Down") {
			break
		}
		up.WriteString(line)
		up.WriteByte('\n')
	}
	return up.String()
}

// tableName returns the name of a table in schema public (or unqualified).
func tableName(rel *pg.RangeVar) (string, bool) {
	if s := rel.GetSchemaname(); s != "" && s != "public" {
		return "", false
	}
	return rel.GetRelname(), true
}

// names returns the strings of a list of String nodes.
func names(nodes []*pg.Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.GetString_().GetSval()
	}
	return out
}

// qualifiedName joins a name list without the schema public and pg_catalog.
func qualifiedName(parts []string) string {
	if len(parts) > 1 && (parts[0] == "public" || parts[0] == "pg_catalog") {
		parts = parts[1:]
	}
	return strings.Join(parts, ".")
}
