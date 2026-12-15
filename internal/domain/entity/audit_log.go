package entity

// AuditLogKind is the field kind of a row of audit_logs. A row outlives its target, so it has
// no owner entity of its own.
type AuditLogKind struct{}

// FieldType returns "audit_log".
func (AuditLogKind) FieldType() Type { return "audit_log" }

// AuditLogID identifies a row of audit_logs.
type AuditLogID = FieldID[AuditLogKind]
