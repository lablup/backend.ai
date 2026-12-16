// Package runtimevariantstore is the store of the runtime variant and the runtime variant
// preset entities that the API server uses. A method runs one operation as one transaction
// through internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the
//     public scope. The gate is the global CREATE. A preset gets the largest rank of its
//     runtime variant plus 100.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with the rows of the table.
//   - PublicSearch reads the whole table after the READ decision on the public scope.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge, which tears the
//     graph node down). A runtime variant that a deployment revision uses is a conflict. The
//     purge of a runtime variant deletes its presets and its deployment revision presets with
//     their graph nodes first; the purge of a preset leaves the values of the revisions that
//     point at it with no preset.
//   - ListByVariant is a pipeline.ReadNested: one page of the presets under each runtime
//     variant.
package runtimevariantstore
