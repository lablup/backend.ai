// Package sessiongroupstore is the store of the session group entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/sessiongroup and writes, and the audit record of the operation commits
// with it (a read has none). There is no service layer.
//
//   - Create is a row.Create spec: the row and its permission graph node, created in the
//     project. The owner is the acting user.
//   - Get, BulkGet and GlobalSearch are one line each that calls internal/store/api/standard
//     with sessionGroupRows. A group a replica group owns is NotFound for Get and BulkGet.
//   - ScopedSearch reads the groups of domains, projects and users after the READ of every
//     scope and leaves out the groups a replica group owns. A domain scope becomes the
//     projects of the domain.
//   - ListUnder reads the session groups of one parent, the list field under a parent, with pipeline.ReadUnder.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//   - Update changes the placement. Purge and PartialBulkPurge call standard.PurgeNow and
//     standard.PartialBulkPurgeNow: a group a replica group owns is a conflict, and the
//     sessions of the group keep no group (the foreign key sets NULL).
//
// It imports internal/domain and internal/store/common and internal/store/api.
package sessiongroupstore
