// Package vfolderstore is the store of the vfolder that the API server uses. A method runs one
// operation as one transaction through internal/store/api/pipeline.
//
//   - Create and Clone make a vfolder in the state creating, with its permission graph node, in
//     a project: they check the volume, the storage policy and the limit of the number of
//     vfolders, and give the default mount permission of the storage profile. The worker makes the folder.
//   - PartialBulkCreate runs Create for each item, each in its own transaction: the gate asks
//     the CREATE of each item in its own project, which a bulk requirement does not express.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard. The store fills Permissions and MountPermission of the
//     acting user on every vfolder it returns, and OwnerUserEmail, OwnerProjectName and
//     OwnerProjectType of the owning project, with no permission on the user or the project.
//     BulkGet reads any number of vfolders with the same number of statements that read rows.
//   - SoftDelete, Restore and Purge, with their partial bulk forms, move the vfolder between
//     ready (or failed) and deleted, and request the purge, which the worker finishes.
//   - Purge and PartialBulkPurge wake the worker only when a request changed a row.
//   - ListSessions is a pipeline.ReadNestedSessions: one page of the sessions that mount the
//     vfolder, after the READ of the vfolder, with the READ of each session as a condition of
//     the statement.
//   - PutMountPolicy, PurgeMountPolicy and ListMountPolicies are the field of the mount policy
//     of a user.
//   - ScopedSearch, MySearch and GlobalAggregate read the vfolders of scopes, of the caller, and
//     the counts.
//   - ListUnder reads the vfolders of one parent, the list field under a parent, with pipeline.ReadUnder.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package vfolderstore
