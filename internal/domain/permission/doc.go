// Package permission holds the types, rules and operations of the permission of a role: a row
// of `permissions` that gives one operation on one entity type. It has no state and no entity
// node: the row is a field of its role, and every change of the list touches `roles.updated_at`.
package permission
