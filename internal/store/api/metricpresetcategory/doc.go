// Package metricpresetcategorystore is the store of the metric preset category entity that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the
//     public scope. The gate is the global CREATE.
//   - Get, BulkGet, Update and GlobalSearch are one line each that calls
//     internal/store/api/standard with metricPresetCategoryRows.
//   - PublicSearch reads the whole table after the READ decision on the public scope.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge, which tears the
//     graph node down). The presets of the category keep their row and their category
//     becomes NULL.
package metricpresetcategorystore
