// Package entityshare holds the types and the pure rules of the entity share: the row of
// entity_shares as the layers see it and the operations the gate decides.
//
// A share is an entity owned by its target. It does not open a transaction or run SQL. It
// imports internal/domain/{entity,query,errcode,rbac} only.
package entityshare
