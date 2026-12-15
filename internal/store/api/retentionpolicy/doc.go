// Package retentionpolicystore is the store of the retention policy entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline.
// There is no service layer. The sweep that deletes the records is the worker's.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the global
//     scope. The gate is the global CREATE. A second policy of one category is a conflict.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with policyRows.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge).
package retentionpolicystore
