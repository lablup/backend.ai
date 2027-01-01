// Package session holds the types and the pure rules of the session entity and its fields,
// the kernel group and the kernel: the rows as the layers see them, the lifecycle values,
// the inputs of the operations and their checks, the search input and the operations the gate
// decides. It does not open a transaction or run SQL: the store reads, calls a function here
// and writes. It imports internal/domain/{entity,container,query,patch,errcode,rbac,lifecycle} only.
package session
