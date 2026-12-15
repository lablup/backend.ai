// Package clientipmasking holds the types and the pure rules of the client IP masking policy
// entity: the row, the inputs of the operations and their checks, the search input, the
// operations the gate decides, and the masking of an address by a policy. It does not open a
// transaction or run SQL. It imports internal/domain/{entity,query,patch,errcode,rbac} only.
package clientipmasking
