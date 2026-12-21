package entity

// AuditLogKind is the field kind of a row of audit_logs. A row outlives its target, so it has
// no owner entity of its own.
type AuditLogKind struct{}

// FieldType returns "audit_log".
func (AuditLogKind) FieldType() Type { return "audit_log" }

// Dangling marks the kind as a dangling field.
func (AuditLogKind) Dangling() {}

// AuditLogID identifies a row of audit_logs.
type AuditLogID = FieldID[AuditLogKind]
