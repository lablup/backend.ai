// Package metricpresetcategorystore is the store of the metric preset category catalog that the
// API server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create inserts the row. The gate is the global CREATE, so a superadmin only.
//   - Update and GlobalSearch are one line each that calls internal/store/api/standard with
//     metricPresetCategoryRows.
//   - Get, BulkGet and PublicSearch are reads of every signed-in user (standard.SignedInGet, SignedInBulkGet,
//     SignedInSearch).
//   - Purge and PartialBulkPurge delete the row in the request. The presets of the category keep
//     their row and their category becomes NULL.
package metricpresetcategorystore
