// Package executionenvironmentstore is the store of the execution environment entity that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the
//     global scope, so only a superadmin or a role with the global permission reaches it. The
//     gate is the global CREATE. The row names the credential that holds the token; the
//     credential must be of the kind `token` and readable by the caller, and no query reads its
//     secret.
//   - Update changes the fields sent; the name and the kind never change. A null data gid,
//     CA bundle, node pool label or GPU and Pod setting clears it to the default of the runtime.
//     The device attribute map is a jsonb object of strings. `network_isolation` is
//     never cleared by null; a null `gateway_namespace` clears it to the default of the runtime.
//   - Create, a change of the resource group or the node pool label and Purge write the cluster of
//     the resource group (store/common/groupcluster) with the old columns. A group that has
//     another environment is a conflict.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with executionEnvironmentRows.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge, which tears the
//     graph node down). An environment that an agent or a network still names is a conflict
//     (the FK is RESTRICT). The lease row is the worker's table: the worker deletes it once
//     the environment is gone (store/worker/lease).
package executionenvironmentstore
