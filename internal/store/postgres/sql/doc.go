// Package sql holds the fixed queries of the store in `queries/` and the tests of the
// sqlc frame. `gen` is the code sqlc generates from them (`sqlc.yaml` at the repository
// root). This package has no code of its own (`internal/AGENTS.md`, "Store generation").
package sql

//go:generate go tool sqlc generate -f ../../../../sqlc.yaml
