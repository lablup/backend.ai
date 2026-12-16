// Package rolepresetstore is the store of the role preset and of its permission presets that
// the API server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline.
//
//   - Create is a row.Create spec in the global scope: the preset, its permission presets and its
//     graph node, in one transaction. It makes no role in a scope that exists already.
//   - Get, BulkGet, GlobalSearch, Update, SoftDelete, Restore and their partial bulk forms call
//     internal/store/api/standard. Purge and PartialBulkPurge call standard.PurgeNow: a preset has
//     no desired state, and the row and its permission presets are deleted in the request.
//   - A change of the name or the template renames the roles made from the preset, a change of
//     autoAssign sets the flag of those roles, and a change of the permission presets makes the
//     permissions of those roles equal to the preset. The propagation is part of the transaction
//     of the change and writes derived roles in batches of rolepreset.PropagationBatch. A
//     soft delete leaves the derived roles as they are.
//   - AddPermissions, RemovePermissions and ReplacePermissions change the permission presets.
//     A replace locks the preset (FOR UPDATE) and compares expectedUpdatedAt with
//     `role_presets.updated_at`, and every change of the list touches that time.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package rolepresetstore
