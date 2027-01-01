// Package rolestore is the store of the role entity and of its relation to users that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/role and writes, and the audit record of the operation commits with it (a
// read has none). There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node, created in the
//     scope that owns the role. The source is custom.
//   - Get, BulkGet, GlobalSearch, Update, SoftDelete, Restore and their partial bulk forms call
//     internal/store/api/standard with roleRows. A role of the source system is a conflict for
//     an update, a soft delete and a purge.
//   - Purge and PartialBulkPurge call standard.PurgeNow: the role has no desired state, and the
//     row, its permissions and its relations are deleted in the request. A role that is not
//     soft deleted is a conflict.
//   - Link, Unlink and their partial bulk forms write role_user_relations and no graph row: the
//     membership of a project is changed by a join and a leave of the project only. A role of a
//     project is granted to a user the project holds (graph.Writer.DirectMembers).
//   - GlobalAggregate and GlobalCursorSearch read the roles of the whole table.
//   - The rolePreset filter is a to-one relation to role_presets (search.NewRelation). A preset is
//     not owned by the role: it is read with the READ of the preset, so a scoped search whose
//     filter uses rolePreset (nested filters included) limits the presets to the ones the acting
//     user may read (Gate.Unrestricted, Gate.Bulk over the presets of the roles of the scopes),
//     and a preset it may not read is no preset. Each of some, every and none relates only a
//     ready preset unless its own filter names a state, and exists counts the ready presets.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package rolestore
