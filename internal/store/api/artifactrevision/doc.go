// Package artifactrevisionstore is the store of the artifact revision that the API server
// uses. A revision is a field of an artifact: the gate asks the permission of the artifact
// that owns it (rbac.FieldOwnerRequirement), and the store reads the owner in the transaction.
// A method runs one operation as one transaction through internal/store/api/pipeline.
//
//   - Get, BulkGet and GlobalSearch read revisions. ListByArtifact reads the revisions under
//     several artifacts.
//   - Import, Cancel, Cleanup, Approve and Reject (and the partial bulk forms of Import and
//     Cleanup) write the request or the decision the rules of internal/domain/artifactrevision
//     allow, and record the change of desired_state or state. An import and a cleanup wake the
//     revision Machine; the worker does the rest.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package artifactrevisionstore
