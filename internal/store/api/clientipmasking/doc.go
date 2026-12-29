// Package clientipmaskingstore is the store of the client IP masking policy entity that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the global
//     scope. The gate is the global CREATE. A second policy of one target type is a conflict.
//   - Get, BulkGet, Update and GlobalSearch are one line each that calls
//     internal/store/api/standard with policyRows.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge). The target type
//     then follows the default policy.
//   - AuditMasker is the audit.Masker: it masks the client address of an audit record.
package clientipmaskingstore
