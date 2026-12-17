// Package artifactstore is the store of the artifact that the API server uses. A method runs
// one operation as one transaction through internal/store/api/pipeline: the gate decides, the
// body reads, calls the rule functions of internal/domain/artifact and writes, and the audit
// record of a write commits with it. There is no service layer.
//
//   - Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, PartialBulkSoftDelete,
//     PartialBulkRestore and GlobalSearch are one line each that calls
//     internal/store/api/standard with artifactRows. A search with no condition on `state`
//     returns the ready artifacts only. The filter takes a relation condition on the registry
//     (to-one) and on the revisions, and a `settings` condition of the registry in it on the
//     query keys the entity extensions declare. A relation condition is read with the permission
//     of the artifact, as the search is; it checks no permission on the registry or the revisions.
//   - Purge and PartialBulkPurge delete the row in the request (standard.PurgeNow). An artifact
//     that is not soft deleted, or has a revision that is not scanned or has a request, is a
//     conflict. The revisions go with the row.
//   - ListByRegistry reads the artifacts under several registries with one statement, and
//     GlobalAggregate computes the artifacts in total and by group.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package artifactstore
