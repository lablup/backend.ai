// Package auditlogstore is the store of the audit log read that the API server uses. A row of
// audit_logs outlives its target, so the searches take the target of a scoped read as an
// argument. Each runs through internal/store/api/pipeline and records no audit entry. The
// write side of the table is internal/store/api/audit.
//
//   - GlobalSearch and GlobalCursorSearch read the records of every target. The gate is the
//     global READ of the records (rbac.GlobalRequirement).
//   - ScopedSearch and ScopedCursorSearch read the records of a target: an entity (the records
//     that name it or have it as a scope), or a user (the records the user requested). The gate
//     is the READ of the target, or the global READ of the records (rbac.FieldRequirement).
//   - SearchScopes reads the scopes of one record, ordered by (scope_type, scope_id). The gate is the READ of any one candidate owner
//     of the record (the entity it is about, each scope it recorded, the user who triggered it),
//     or the global READ of the records (rbac.FieldOwnerCandidatesRequirement).
//   - GlobalAggregate counts the records in total and by group (the global READ).
//   - The order is fixed to created_at DESC, id DESC. The cursor searches leave out a record
//     within the settle window of Options. Every read declares ReadStandbyPermissionOnly
//     (BEP-1094).
package auditlogstore
