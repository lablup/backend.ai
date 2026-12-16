// Package idlecheckerstore is the store of the idle checker entity that the API server uses.
// A method runs one operation as one transaction through internal/store/api/pipeline. There
// is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the global
//     scope. The gate is the global CREATE. The type is an entity extension of the registry,
//     and its shape checks the settings; a utilization checker names a session metric preset
//     and its labels.
//   - Get, BulkGet, Update, PartialBulkUpdate, Purge, PartialBulkPurge and GlobalSearch are one
//     line each that calls internal/store/api/standard with idleCheckerRows. A purge deletes
//     the row; the foreign keys delete its bindings and session checks.
//   - Link relates a scope and a checker (row.CreateRelation: the scope governs the checker
//     under READ). Unlink, Enable and Disable are decided on the scope alone. The partial bulk
//     forms run each pair in a savepoint.
//   - ListUnderScopes is a pipeline.ReadScopeEach: one page of the bindings under each scope of
//     one type, empty for a scope the acting user cannot read in.
//   - ListSessionChecks is a pipeline.ReadNested: one page of the checks under each session.
//     ExcludeSessions and IncludeSessions upsert the check of each session and checker pair
//     after the UPDATE decision on the session.
//   - Types lists the checker types of the entity extension registry.
package idlecheckerstore
