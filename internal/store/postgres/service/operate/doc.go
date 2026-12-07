// Package operate runs the transaction flow of an operation of an API server entity
// store, so every entity store runs it the same way. The store passes the typed operation,
// the ids and the body; the package decides, runs and records.
//
//   - Single and Global run a write as one transaction. The gate decides first and the
//     body runs after it, both in a savepoint, so a refusal or a failure leaves no write of
//     the body. One audit entry records how it ended (Succeeded, Refused or Failed) and
//     commits with the transaction. The error of the gate or the body is returned after the
//     commit. A failure to record the entry rolls back everything and is returned.
//   - ReadSingle and ReadGlobal run the gate and then the body in one transaction and
//     record no audit entry.
//   - Bulk decides every item with Gate.Bulk once. A denied item is a failure with a
//     Forbidden error and its body does not run; each other item runs in its own savepoint,
//     so its failure undoes only its own writes. Each item gets an audit entry and the
//     results keep the request order. A failure of an item is not an error of the call; a
//     context without a principal is.
//
// The gate method follows the type of the operation: SingleOp for Single and ReadSingle,
// GlobalOp for Global and ReadGlobal, BulkOp for Bulk.
//
// It imports internal/domain and the other packages of internal/store/postgres; an entity
// store imports it.
package operate
