// Package metricchartstore is the store of the metric charts (BEP-1097). A chart is a field of
// its user and the gate decides on the user (rbac.FieldOwnerRequirement).
//
//   - Create counts the charts of the user under a lock of its row, so concurrent creates do not
//     pass the limit of Options.
//   - Update checks the changed chart as a whole. Purge and PartialBulkPurge delete the rows.
//   - Get, BulkGet and the searches read after the read of the user.
package metricchartstore
