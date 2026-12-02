// Package schema holds the table and column names of the migrations as constants.
// tables.go is generated from `migrations/*.sql`; do not edit it. A new migration
// changes it through `go generate ./...`.
//
// A table constant is its name in CamelCase (`Domains`) and a column constant is
// `<Table><Column>` (`DomainsName`). A column constant holds the bare column name.
// The package imports nothing; the search frame takes these types instead of strings.
package schema

//go:generate go run github.com/lablup/backend.ai/tools/dbschema -migrations ../../../../migrations -out tables.go

// Table is a table name.
type Table string

// Column is a column name without the table.
type Column string
