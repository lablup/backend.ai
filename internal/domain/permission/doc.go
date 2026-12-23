// Package permission holds the types, rules and operations of the permission of a role: a row
// of `permissions` that gives one operation on one entity type. It has no state and no entity
// node: the row is a field of its role, and every change of the list touches `roles.updated_at`.
//
// A permission type is an entity kind or `scope_admin`. A field has none: the bits of its
// owner decide a field with an owner, and the READ of the entity a row records decides a
// dangling field (BEP-1102).
package permission
