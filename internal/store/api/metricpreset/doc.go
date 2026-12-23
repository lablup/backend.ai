// Package metricpresetstore is the store of the metric preset catalog that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline. There is no
// service layer.
//
//   - Create inserts the row. The gate is the global CREATE, so a superadmin only. A query
//     template that is not PromQL is refused, on create and on update (QueryChecker).
//   - Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with metricPresetRows.
//   - Get, BulkGet and PublicSearch are reads of every signed-in user, one line each
//     (standard.SignedInGet, SignedInBulkGet, SignedInSearch).
//   - ListByCategory reads one page of the presets under each category, for every signed-in
//     user (pipeline.ReadSignedIn).
//   - Purge and PartialBulkPurge delete the row in the request. A preset that an auto scaling
//     rule or an idle checker uses is a conflict (the RESTRICT foreign keys). An update of the
//     target type of such a preset is a conflict too.
package metricpresetstore
