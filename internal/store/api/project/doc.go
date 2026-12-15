// Package projectstore is the store of the project entity that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline, as the store of
// the domain does (internal/store/api/domain).
//
//   - Create is an row.CreateWithRoles spec in a domain: the row, the permission graph node,
//     the preset roles and the domain and global scopes that own and govern the project, and
//     the first state in the transition history. The gate is the CREATE of the project type in
//     the domain. A project created here is general.
//   - Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, Purge, their partial bulk
//     forms and GlobalSearch are one line each that calls internal/store/api/standard with
//     projectRows. GlobalSearch returns the ready projects when the filter names no state.
//   - A soft delete of a personal project and a purge request of a personal project that has
//     an owner are conflicts. The statements refuse them and the guards name the conflict.
//   - Join and Leave are pipeline.Join and pipeline.Leave on a MembershipChange. Admit reads
//     the project, applies project.CheckJoin or project.CheckLeave and leaves out the users
//     of another domain.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package projectstore
