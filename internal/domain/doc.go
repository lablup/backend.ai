// Package domain holds the types the layers share. Its subpackages are:
//
//   - entity: typed entity identifiers and the entity kinds
//   - entity/<entity>: the kind and the identifier of an entity added later (AGENTS.md)
//   - rbac: the system roles, the permission bits and the operation shapes
//   - query: page, order, result, the filter primitives and the search input interfaces
//   - capability: the operation groups the API calls a store through
//   - patch: the three states of an update input (omitted, value, null)
//   - errcode: entity, field and system errors with an error_code
//
// entity imports only the standard library and github.com/google/uuid. An
// entity/<entity> subpackage imports internal/domain/entity and the standard library. The
// other subpackages import the lower subpackages of domain, github.com/google/uuid and the
// standard library.
package domain
