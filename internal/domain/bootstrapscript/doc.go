// Package bootstrapscript holds the types and the pure rules of the bootstrap script field of
// a user and its revisions: the rows as the layers see them, the inputs of the operations and
// their checks, the search inputs and the operations the gate decides. It does not open a
// transaction or run SQL. It imports internal/domain/{entity,query,errcode,rbac} only.
package bootstrapscript
