// Package storagevolumestore is the store of the storage volume that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline: the gate
// decides, the body reads, calls the rule functions of internal/domain/storagevolume and
// writes, and the audit record of a write commits with it. There is no service layer.
//
//   - Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, their partial bulk forms and
//     GlobalSearch are one line each that calls internal/store/api/standard with volumeRows. A
//     volume is declared by a service, so there is no create, and the table has no purge.
//   - Update of a volume that sets its storage group needs a superadmin, and the new storage
//     group owns and governs the volume in place of the old one (graph.Transfer).
//   - BulkGetUsable reads volumes on the criterion of MyPermissions (`VFolder.storageVolume`): a
//     ready volume the acting user may use is readable, whatever its storage group is, and a
//     superadmin and a monitor read every volume, a deleted one too.
//   - GlobalSearch returns the ready volumes when the filter, or a filter nested in it, names no
//     `state`.
//   - GlobalAggregate computes the volumes in total and by group with the gate and the filter of
//     GlobalSearch.
//   - ListUnderBackends reads one page of the volumes under each of several storage backends.
//   - ListUnderStorageGroups reads one page of the volumes under each of several storage groups.
//   - MyPermissions reads the permissions the storage policies of the acting user, the projects
//     of the user and the domain allow on each ready volume. It reads the assignment tables with
//     one statement and has no store of its own for them.
//
// A volume is declared by a service. A path that inserts a volume row is to write its graph
// rows in the same transaction: the node, the self own and govern rows, the global scope, and
// the storage group as a scope when the volume has one (graph.ProvisionIn with both scopes). An
// update of the storage group moves the scope (graph.Transfer). No decision reads the own and
// govern edges of the storage group today.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package storagevolumestore
