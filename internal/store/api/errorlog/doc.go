// Package errorlogstore is the store of the error log that the API server uses. An error log
// is a field of the user who reported it. A method runs one operation as one transaction
// through internal/store/api/pipeline.
//
//   - Create is a pipeline.Writer that asks the update of the acting user and makes the row
//     with row.CreateField. It has no graph row.
//   - GlobalSearch reads the rows after the global read; ScopedSearch after the read of the
//     owner user, or the global read when it does not pass (rbac.FieldRequirement). A scoped
//     search with no condition on is_cleared reads the rows that are not cleared.
package errorlogstore
