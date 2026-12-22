// Package artifactregistrystore is the store of the artifact registry that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/artifactregistry and writes, and the audit record of a write commits with
// it. There is no service layer.
//
//   - Create is a row.Create spec: the row, the permission graph node and the global scope that
//     owns and governs the registry. The entity extension of the type checks the settings and
//     the credential type.
//   - Get, BulkGet, Update, PartialBulkUpdate, Purge, PartialBulkPurge and GlobalSearch are
//     one line each that calls internal/store/api/standard with registryRows. Purge deletes
//     the row in the request, and a registry that has artifacts is a conflict. The filter
//     takes a `settings` condition on the query keys the entity extensions declare and a
//     relation condition on the artifacts, which are the ready ones unless the condition names
//     a state in that mode.
//     A relation condition is read with the permission of the registry, as the search is; it
//     checks no permission on the artifacts.
//   - GlobalAggregate computes the registries in total and by group with the gate and the
//     filter of GlobalSearch.
//   - RequestScan adds a scan row, a field of the registry, and wakes the scan Machine.
//     ImportModel is the same scan for one model with a credential and a vfolder, under the READ
//     of the registry; the worker requests the import of the revision it finds.
//     ListScans reads the scans under several registries, GetScans reads scans by id.
//   - SearchReadable searches the registries the caller holds READ on (pipeline.ReadReadable;
//     a superadmin and a monitor read all), and the page is empty when there is none.
//   - Types lists the entity extensions of the registry type.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package artifactregistrystore
