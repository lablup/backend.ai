// Package operate runs the transaction flow of an operation of an API server entity
// store, so every entity store runs it the same way. The store passes the typed operation,
// the ids and the body; the package decides, runs and records. The functions, the gate
// each calls and the audit rows each writes are in service/AGENTS.md.
//
// It imports internal/domain and the other packages of internal/store/postgres; an entity
// store imports it.
package operate
