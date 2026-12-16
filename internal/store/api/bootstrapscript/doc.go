// Package bootstrapscriptstore is the store of the bootstrap script field of a user and its
// revisions that the API server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/bootstrapscript and writes, and the audit record of the operation commits
// with it (a read has none). There is no service layer.
//
//   - A script is a field of its user. Create is a pipeline.Writer that asks the update of the
//     user; an operation by id reads the owner of the script first (rbac.FieldOwnerRequirement).
//   - The script is normalized (CRLF to LF, trimmed) before it is stored. A revision is never
//     changed: AddRevision locks the script and writes the number after the highest one.
//   - SwitchDefault upserts the default row of the user, UnsetDefault removes it when the script
//     is the default. The purge of the default script is a conflict.
//   - ScopedSearch reads the scripts of users after the read of every user, or the global read.
//   - Get, BulkGet, SearchRevisions and BulkGetRevisions need the update of the owner user, since they return the
//     content of the script.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package bootstrapscriptstore
