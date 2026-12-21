// Package vfolderautomountstore is the store of the vfolder auto mount that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline.
//
//   - Create is an row.Create in a project or of a user: the vfolder must belong to the project,
//     or to the personal project of the user, and be ready. The node is created in that scope.
//   - PartialBulkCreate runs Create for each item, each in its own transaction: the gate asks
//     the CREATE of each item in its own scope, which a bulk requirement does not express.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard.
//   - SoftDelete, Restore and Purge, with their partial bulk forms, change state between ready
//     and deleted. Purge deletes the row and its node at once and records the transition to
//     purged.
//   - ScopedSearch reads the auto mounts of projects, users and vfolders. A user scope is the
//     auto mounts held by the user: those of the personal project are held by that project.
//   - ListUnder reads them under one project, user or vfolder, the list field under a parent: the
//     gate is that of ScopedSearch, and a refused parent has an empty page.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package vfolderautomountstore
