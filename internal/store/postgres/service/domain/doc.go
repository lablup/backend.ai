// Package domainstore is the store of the domain entity that the API server uses. A
// method runs one operation as one transaction: the gate decides, the body reads, calls the
// rule functions of internal/domain/domain and writes, and the audit record of the
// operation commits with it. There is no service layer.
//
//   - Create writes the row, the permission graph node and the preset roles.
//   - Get, AdminSearch and Update read and change the fields a user edits.
//   - SoftDelete, Restore and Purge change desired_state only and record the request in
//     transition_history. The worker changes state and cleans up after a purge.
//   - The PartialBulk methods run one item at a time in a savepoint, decide each item
//     with Gate.Bulk and record an audit entry per item.
//
// It imports internal/domain and internal/store/postgres and its subpackages.
package domainstore
