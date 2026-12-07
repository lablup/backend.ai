// Package domainstore is the store of the domain entity that the API server uses. A
// method runs one operation as one transaction through internal/store/postgres/service/operate: the gate decides, the body reads, calls the
// rule functions of internal/domain/domain and writes, and the audit record of the
// operation commits with it (a read has none). There is no service layer.
//
//   - Create is an ops.CreateWithRoles spec: the row, the permission graph node, the preset
//     roles and the global scope that owns and governs the domain.
//   - Get, BulkGet and AdminSearch read after the gate and record no audit entry. Each
//     declares its read target (BEP-1094): AdminSearch is ReadStandby, and Get and BulkGet
//     read the primary.
//     AdminSearch returns the ready domains when the filter, or a filter nested in it, names no `state`.
//   - Update is an ops.Update spec with a guard that names a domain whose purge is
//     requested or under way a conflict.
//   - SoftDelete and Restore are an ops.Update spec that changes state (and deleted_at), and
//     Purge is an ops.RequestPurge spec that sets desired_state to purged on a deleted
//     domain. Each has a guard that names the conflict, and records the change in
//     transition_history (a lifecycle row for state, a request row for desired_state). A
//     repeated request writes and records nothing. The worker sets state to purging and
//     cleans up after a purge.
//   - CreateContainerRegistryRelations and PurgeContainerRegistryRelations are an
//     operate.Relation run each, on a list of domain and registry pairs: the permission is asked
//     of every domain and every registry named, and one refusal refuses all. The body locks the
//     domains in the order of their ids, names a domain whose purge is requested or under way a
//     conflict, and relates (ops.CreateRelation) or unrelates (ops.PurgeRelation) each pair,
//     skipping a pair that is related already or is not related. It returns the pairs it
//     changed, in the order named. One audit row names every end as a scope.
//   - The PartialBulk methods run one item at a time in a savepoint, decide each item
//     with Gate.Bulk and record an audit entry per item.
//
// It imports internal/domain and internal/store/postgres and its subpackages.
package domainstore
