// Package sql holds the tests of the sqlc frame and the `go:generate` line for the
// `queries.sql` of every store (`sqlc.yaml` at the repository root). This package has no
// code of its own (`internal/store/common/sql/AGENTS.md`, "Store generation").
package sql

//go:generate go tool sqlc generate -f ../../../../sqlc.yaml
