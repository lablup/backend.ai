// Package metricpresetstore is the store of the metric preset entity that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the
//     public scope. The gate is the global CREATE.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with metricPresetRows.
//   - PublicSearch reads the whole table after the READ decision on the public scope.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge, which tears the
//     graph node down). A preset that an auto scaling rule or an idle checker uses is a
//     conflict (the RESTRICT foreign keys). An update of the target type of such a preset is
//     a conflict too.
//   - ListByCategory is a pipeline.ReadNested: one page of the presets under each category.
package metricpresetstore
