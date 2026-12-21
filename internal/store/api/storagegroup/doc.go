// Package storagegroupstore is the store of the storage group entity and of the assignments of a
// storage policy and a storage profile to a user, a project or a domain for each storage group.
// The API server uses it. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/storagegroup and writes, and the audit record of the operation commits with
// it (a read has none). There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node, created in the
//     global scope. The gate is the global CREATE.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with storageGroupRows.
//   - Purge and PartialBulkPurge delete the row at once (row.Purge, which tears the graph node
//     down). An assignment or a storage volume that names the group is a conflict.
//   - GlobalAggregate counts the groups (search.Spec.Aggregate).
//   - ReplaceUserAssignments, ReplaceProjectAssignments and ReplaceDomainAssignments replace
//     all the assignments of one target in one transaction (pipeline.Write with a global UPDATE
//     gate, with the row of the target locked). The target, each storage group, each policy and each profile must exist. The
//     target gets a READ share of each group, policy and profile it is assigned, and loses the share of
//     the ones it is no longer assigned that none of its own columns names.
//   - UserAssignmentLists, ProjectAssignmentLists and DomainAssignmentLists read the assignments of several parents (the
//     READ of each parent and of the storage group of each assignment).
//
// It reads the tables of the users, projects, domains and storage volumes with its own queries.
// It imports internal/domain and internal/store/common and internal/store/api.
package storagegroupstore
