// Package resourceslottypestore is the store of the resource slot type entity that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline. There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the
//     public scope. The gate is the global CREATE. A slot name that exists is a conflict.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with slotTypeRows. Update leaves the slot name and the slot
//     type alone.
//   - PublicSearch reads the whole table after the READ decision on the public scope.
//   - Purge and PartialBulkPurge delete the row in the request (row.Purge, which tears the
//     graph node down). A table that still names the slot type refuses it through its RESTRICT
//     foreign key, and db.TranslateError turns that into a conflict.
//   - GlobalAggregate computes the values in total and by group (search.Spec.Aggregate).
package resourceslottypestore
