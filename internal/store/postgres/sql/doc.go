// Package sql holds the fixed queries of the store: `queries/<entity>_service.sql` and
// `queries/<entity>_reconcile.sql`, and the tests that check them against a database.
// `gen` is the code sqlc generates from them (`sqlc.yaml` at the repository root).
// This package has no code of its own.
package sql

//go:generate go tool sqlc generate -f ../../../../sqlc.yaml
