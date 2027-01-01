// Package devicemodelstore is the store of the device model entity that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline. The API
// reads, updates, merges and purges the device models; the node report creates them.
//
//   - Get, BulkGet and GlobalSearch are one line each that calls internal/store/api/standard
//     with deviceModelRows.
//   - PublicSearch reads the whole table after the READ decision on the public scope.
//   - Update, Purge and their partial bulk forms call standard with deviceModelRows. Purge is
//     immediate: the names drivers report go with the row, so the next report of a node
//     with one of them makes the device model again. A node device, a kernel, a kernel group or a revision
//     that refers to it is a Conflict. A recipe does not block it: its device supports of the
//     device model go by the foreign key, and a configuration that named no other stays.
//   - Merge is the one non-standard write. It locks both rows FOR UPDATE in the order of their
//     ids, so a concurrent report cannot add a reference to the removed one, moves every
//     column that refers to device_models (the model names, the node devices, the kernels, the
//     kernel group requests, the recipe device supports and the revisions of deployments and
//     model deployments; TestMergeMovesEveryReference fails
//     for a new foreign key) and purges the source. Where the recipe device supports of the two
//     meet in a revision, an assignment (a configuration with a named condition) wins over
//     "unsupported" and over the mark of a generic configuration, "unsupported" wins over a
//     mark, whichever of the two has it, and otherwise the support of the target stays. A kernel with a device model, not ended and with no recorded device waits for its
//     claim, which names the model, so the merge is a Conflict. A replica without a session, not
//     ended and with no recorded device, waits the same way for the model of its revision.
//   - A component of a deployment group waiting to be made names a device model in its stored
//     values, which no foreign key covers. Merge rewrites them as deployment.DeploymentGroupSpec
//     and Purge is a Conflict while one names the model. A writer of a revision or of a
//     component locks the device model FOR KEY SHARE, so it ends before them or after them.
//   - The names a driver reports (device_model_names) are not read.
//
// A new row of device_models (the node report of BAI-2820) has the graph node of its id, of the
// type device_model, with its self edges and the own and govern edges of the public scope, as a
// row.EntityCreator whose CreatedIn is the public scope makes them. A row without them is read
// by no one but a superadmin or a monitor.
package devicemodelstore
