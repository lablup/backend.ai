// Package executionenvironmentstore is the store of the execution environment entity that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the
//     global scope, so only a superadmin or a role with the global permission reaches it. The
//     gate is the global CREATE. The row names the credential that holds the token; no query
//     reads the credential.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with executionEnvironmentRows.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge, which tears the
//     graph node down). The agents the environment reported keep their row and the
//     reference becomes NULL.
package executionenvironmentstore
