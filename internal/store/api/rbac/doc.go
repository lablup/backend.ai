// Package rbacstore defines the Gate that decides, in the transaction of an entity
// operation, whether the acting user of a request may run it, and the PermissionReader that runs the SQL
// of the own and govern checks. It imports internal/store/common/db and internal/domain.
package rbacstore
