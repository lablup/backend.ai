// Package resourcegroupstore is the store of the resource group entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/resourcegroup and writes, and the audit record of the operation commits
// with it (a read has none). There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node, created in the
//     global scope. A create with no scheduling profile takes the default one.
//   - Get, BulkGet and GlobalSearch are one line each that calls internal/store/api/standard
//     with resourceGroupRows.
//   - Update is a pipeline.Writer whose References hold the superadmin gate of the profile
//     fields. PartialBulkUpdate runs an item that sets a profile field as an Update, and the
//     other items through standard.PartialBulkUpdate.
//   - Purge and PartialBulkPurge call standard.PurgeNow and standard.PartialBulkPurgeNow, which
//     delete the row at once. A resource group that an agent, a session, a deployment, a
//     deployment revision or a session template names is a conflict. The resource group has no state.
//   - GlobalAggregate computes the values in total and by group (search.Spec.Aggregate).
//   - Info reads the resources of resource groups from their alive agents (pipeline.ReadBulk).
//
// It imports internal/domain and internal/store/common and internal/store/api.
package resourcegroupstore
