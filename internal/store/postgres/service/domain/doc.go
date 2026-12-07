// Package domainstore is the store of the domain entity that the API server uses. A
// method runs one operation as one transaction through internal/store/postgres/service/operate: the gate decides, the body reads, calls the
// rule functions of internal/domain/domain and writes, and the audit record of the
// operation commits with it (a read has none). There is no service layer.
//
//   - Create is an ops.CreateWithRoles spec: the row, the permission graph node, the preset
//     roles and the global scope that owns and governs the domain.
//   - Get, BulkGet, LookupName, LookupNames, AdminSearch and History read after the gate and
//     record no audit entry. Each declares its read target (BEP-1094): AdminSearch is
//     ReadStandby, History is ReadStandbyPermissionOnly, and the others read the primary.
//     AdminSearch adds no condition: the filter names the desired state it wants.
//   - Update is an ops.Update spec with a guard that names a purged domain a conflict.
//   - SoftDelete, Restore and Purge lock the row, ask the lifecycle table whether the move
//     is allowed, write desired_state once and record the change in transition_history. A
//     repeated request writes and records nothing. The worker changes state and cleans up
//     after a purge.
//   - The PartialBulk methods run one item at a time in a savepoint, decide each item
//     with Gate.Bulk and record an audit entry per item.
//
// It imports internal/domain and internal/store/postgres and its subpackages.
package domainstore
