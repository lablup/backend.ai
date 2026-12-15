// Package deploymentstore is the store of the deployment entity that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline: the gate
// decides, the body reads, calls the rule functions of internal/domain/deployment and writes,
// and the audit record of the operation commits with it (a read has none).
//
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with deploymentRows, the row interfaces of the table.
//   - Get and BulkGet read the primary, and GlobalSearch is ReadStandby.
//   - Update is a row.Update spec with a guard that names a deployment whose termination is
//     requested a conflict. Changing replica_count clears desired_replica_count, and a change
//     of the strategy or its settings is checked against the row in the same transaction.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package deploymentstore
