// Package project holds the types and the pure rules of the project entity: the row as the
// layers see it, the lifecycle rules of its three types, the inputs of the operations and
// their checks, the search input and the operations the gate decides. It does not open a
// transaction or run SQL.
// It imports internal/domain/{entity,query,patch,errcode,rbac,lifecycle} only.
package project
