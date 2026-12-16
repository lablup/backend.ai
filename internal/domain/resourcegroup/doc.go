// Package resourcegroup holds the types and the pure rules of the resource group entity: the
// row as the layers see it, the inputs of the operations and their checks, the search and
// aggregate input and the operations the gate decides. It also holds the relations to the
// scopes (a domain, a project, a user) and to a storage volume, the scoped search scope and the
// assignments of a resource policy and a session profile. It does not open a transaction or run
// SQL. It imports internal/domain/{entity,query,patch,errcode,rbac} only.
package resourcegroup
