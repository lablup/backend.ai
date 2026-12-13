// Package domain holds the types the layers share. Its subpackages are:
//
//   - entity: typed entity identifiers and the entity kinds
//   - rbac: the system roles, the permission bits and the operation shapes
//   - query: page, order, result and the filter primitives
//   - patch: the three states of an update input (omitted, value, null)
//   - errcode: entity, field and system errors with an error_code
//
// entity imports only the standard library and github.com/google/uuid. The
// other subpackages import entity, github.com/google/uuid and the standard library.
package domain
