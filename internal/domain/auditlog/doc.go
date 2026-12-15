// Package auditlog holds the types and the pure rules of the audit log read: the record of
// audit_logs as the layers see it, the filter and the inputs of the offset and cursor searches
// and of the aggregate, and the operations the gate decides.
//
// A record is a field row that outlives its target: it stays after the target is purged. The
// searches take the target of a scoped read as an argument. The write side is
// internal/store/api/audit. It does not open a transaction or run SQL. It imports
// internal/domain/{entity,query,errcode,rbac} only.
package auditlog
