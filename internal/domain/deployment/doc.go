// Package deployment holds the types and the pure rules of the deployment entity: the row as
// the layers see it, its state values, the inputs of the operations and their checks, the
// search input and the operations the gate decides. It does not open a transaction or run
// SQL: the store reads, calls a function here and writes. It imports
// internal/domain/{entity,query,patch,errcode,rbac,replicagroup} only.
package deployment
