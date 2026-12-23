// Package runtimevariantstore is the store of the runtime variant and the runtime variant
// preset entities that the API server uses. A method runs one operation as one transaction
// through internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the
//     public scope. The gate is the global CREATE. A preset gets the largest rank of its
//     runtime variant plus 100.
//   - Seed of each store makes the row of a seed file with the id of the file (and, for a
//     preset, its rank) and its node in the public scope, and leaves a row of the id or the
//     name as it is. It runs as the worker (pipeline.WriteAsWorker), so it needs no acting user
//     and writes no audit entry, and a second run with the same input changes nothing.
//     MissingVariants returns the ids no runtime variant has, for the check before a seed.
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
