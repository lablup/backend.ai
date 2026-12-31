// Package schema holds the table and column names of the migrations as constants.
// tables.go is generated from `migrations/*.sql` and the column types of `sqlc.yaml`; do
// not edit it. A new migration changes it through `go generate ./...`, which also writes
// table_hashes.txt, the hash of the definition of every table.
//
// A table constant is its name in CamelCase (`Domains`) and a column constant is
// `<Table><Column>` (`DomainsName`). A column constant is a Col[T], which carries the
// table and the type of the values the column holds. T is the Go type of the `column:`
// override of `sqlc.yaml` (`entity.DomainName`), or else the Go type of the SQL type of the
// column (text is string, jsonb is []byte, numeric is pgtype.Numeric); no column is `any`.
// The search frame takes these constants instead of strings.
package schema

import "strings"

//go:generate go run github.com/lablup/backend.ai/tools/dbschema -migrations ../../../../migrations -sqlc ../../../../sqlc.yaml -out tables.go -hashes table_hashes.txt

// Table is a table name.
type Table string

// Column is a column name without the table.
type Column string

// Col is a column of a table that holds values of type T. Its value is `table.column`.
// Build one only through the generated constants.
type Col[T any] string

// Table returns the table of the column.
func (c Col[T]) Table() Table {
	t, _, _ := strings.Cut(string(c), ".")
	return Table(t)
}

// Name returns the column name without the table.
func (c Col[T]) Name() Column {
	_, n, _ := strings.Cut(string(c), ".")
	return Column(n)
}

// AnyCol is a Col of any value type. Code that does not look at the values takes it.
type AnyCol interface {
	Table() Table
	Name() Column
}
