// Package sessionprofilestore is the store of the session profile API (REST tag
// session-profiles, GraphQL SessionProfile).
//
//   - Create is a pipeline write decided on the global singleton (rbac.GlobalRequirement): only
//     a superadmin passes it. It makes the row, its permission graph node, and the rows of its
//     kernel resources and mounts.
//   - Update, PartialBulkUpdate, Purge and PartialBulkPurge are one line each that calls
//     internal/store/api/standard with profileRows (SingleRequirement on the id). An update
//     replaces a list it is given and keeps one it leaves out, in the transaction that holds
//     the lock of the row. A purge deletes the row, its kernel rows and its graph node in the
//     request; a user, a project, a domain or a resource group that names it is a conflict.
//   - Get and BulkGet are the standard reads (SingleRequirement READ). GlobalSearch and
//     GlobalAggregate are decided by GlobalRequirement READ; ScopedSearch by ScopeRequirement
//     READ on the users, the projects and the domains it names, and returns the profiles those
//     scopes point at (users.session_profile_id and the same column of projects and domains).
//   - A resource names a resource slot type by its slot name, a default image an image, and a
//     mount a vfolder. A name or an id that does not exist is invalid input.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package sessionprofilestore
