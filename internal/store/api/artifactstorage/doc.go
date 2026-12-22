// Package artifactstoragestore is the store of the artifact storage that the API server uses.
// A method runs one operation as one transaction through internal/store/api/pipeline: the
// gate decides, the body reads, calls the rule functions of internal/domain/artifactstorage
// and writes, and the audit record of a write commits with it. There is no service layer.
//
//   - Create is a row.Create spec: the row, the permission graph node and the global scope that
//     owns and governs the storage. The settings are checked against the entity extension of
//     the type, and the credential against its credential types.
//     `is_default` marks the storage an import with no vfolder goes to; a create or an update that
//     sets it clears the mark of the former default in the same transaction.
//   - Get, BulkGet, Purge, PartialBulkPurge and GlobalSearch are one line each that calls
//     internal/store/api/standard with storageRows. The table has no state, so a purge deletes
//     the row in the request, and a namespace that names the storage makes it a conflict.
//   - Update is its own pipeline write: an input that sends is_default needs the global
//     permission of a create beside the update. PartialBulkUpdate runs each such item as an
//     Update and the other items as one bulk write.
//   - GlobalAggregate computes the storages in total and by group with the gate and the filter
//     of GlobalSearch.
//   - ListNamespaces reads one page of the namespaces under each of several storages.
//   - Types lists the entity extensions.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package artifactstoragestore
