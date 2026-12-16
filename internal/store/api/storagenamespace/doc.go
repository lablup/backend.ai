// Package storagenamespacestore is the store of the storage namespace that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline.
//
//   - Create is a row.Create spec: the row, the permission graph node, and the global scope and
//     the artifact storage that own and govern the namespace. The rule of the namespace
//     depends on the type of the storage.
//   - Get, BulkGet, Purge, PartialBulkPurge and GlobalSearch are one line each that calls
//     internal/store/api/standard with namespaceRows. The table has no state, so a purge
//     deletes the row in the request, and an artifact revision that names the namespace makes
//     it a conflict.
//   - ListUnderStorages reads one page of the namespaces under each of several storages.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package storagenamespacestore
