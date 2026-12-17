// Package appconfigstore is the store of the app config entities (definition, allow list
// item, fragment) that the API server uses. A method runs one operation as one transaction
// through internal/store/api/pipeline; there is no service layer.
//
//   - Get, BulkGet and GlobalSearch of an entity call internal/store/api/standard with the
//     row interfaces of its table.
//   - Create is a pipeline.Writer that makes the row and its permission graph node in the
//     global scope.
//   - Purge and PartialBulkPurge are a pipeline.Writer and a pipeline.BulkWriter: an entity
//     with no state is deleted in the request, with the rows and the graph nodes that depend
//     on it.
//   - ScopedSearch of the fragments limits the definitions that a `definition` relation filter
//     reads to those the acting user may read (the READ of the definition BulkGet); GlobalSearch
//     and a user that reads every definition are not limited.
package appconfigstore
