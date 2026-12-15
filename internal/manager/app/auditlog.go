package app

// auditLogSlot is the slot of the AuditLog (REST tag auditlogs). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type auditLogSlot struct{ emptySlot }
