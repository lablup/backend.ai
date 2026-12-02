// Package sql holds the fixed queries of the store: `queries/<entity>_service.sql` and
// `queries/<entity>_reconcile.sql`, and the tests of the sqlc frame. `gen` is the code
// sqlc generates from them (`sqlc.yaml` at the repository root). This package has no
// code of its own. There is no query yet, so there is no `go:generate` line
// (`internal/AGENTS.md`, "Store generation").
package sql
