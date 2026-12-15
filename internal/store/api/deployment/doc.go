// Package deploymentstore is the store of the deployment entity that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline: the gate
// decides, the body reads, calls the rule functions of internal/domain/deployment and writes,
// and the audit record of the operation commits with it (a read has none).
//
//   - Get, BulkGet, Update and PartialBulkUpdate are one line each that calls
//     internal/store/api/standard with deploymentRows, the row interfaces of the table.
//   - GlobalSearch is a pipeline.Reader that reads the standby and fills the current revision
//     of each deployment of the page.
//   - currentRevisionId is the current_revision_id of the primary replica group.
//   - Get and BulkGet read the primary.
//   - Terminate and PartialBulkTerminate are pipeline.Writer and pipeline.BulkWriter types that
//     write desired_state terminated (and force_requested_at for a forced request), record the
//     desired_state change and wake the reconciler after the commit. A repeated request
//     writes nothing.
//   - Update is a row.Update spec with a guard that names a deployment whose termination is
//     requested a conflict. Sending replicaCount alone sets desired_replica_count to NULL, and a change
//     of the strategy or its settings is checked against the row in the same transaction.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package deploymentstore
