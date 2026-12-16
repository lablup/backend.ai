// Package permissionstore is the store of the permissions of a role that the API server uses.
// A permission is a field of its role, so every write gates on UPDATE of the role and touches
// `roles.updated_at`; there is no graph row. A method runs one operation as one transaction
// through internal/store/api/pipeline.
//
//   - Add gives permissions to one role, Remove deletes permissions by id and Replace makes the
//     list of one role equal to the input. A replace locks the role (FOR UPDATE) and compares
//     expectedUpdatedAt with `roles.updated_at`.
//   - GlobalSearch and ScopedSearch read `permissions`; the scope is a role.
//   - A pair of an entity type and an operation outside the matrix of internal/domain/permission
//     is invalid input, and a pair the role holds is a conflict.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package permissionstore
