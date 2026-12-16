// Package storagegroup holds the types and the pure rules of the storage group entity and of
// the assignments of a storage policy and a storage profile to a user, a project or a domain
// for each storage group: the rows as the layers see them, the inputs of the operations and
// their checks, the search and aggregate input and the operations the gate decides. It does
// not open a transaction or run SQL. It imports internal/domain/{entity,query,patch,errcode,rbac}
// only.
package storagegroup
