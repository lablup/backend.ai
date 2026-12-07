// Package domain holds the types and the pure rules of the domain entity: the row as
// the layers see it, the lifecycle values and their transitions, the inputs of the
// operations and their checks, the search input and the operations the gate decides.
// It does not open a transaction or run SQL: the store reads, calls a function here and
// writes. It imports internal/domain/{entity,query,patch,errcode,rbac,lifecycle} only.
package domain
