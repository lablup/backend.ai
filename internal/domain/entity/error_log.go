package entity

// ErrorLogKind is the field kind of a row of error_logs. The owner of a row is the user who
// reported it.
type ErrorLogKind struct{}

// FieldType returns "error_log".
func (ErrorLogKind) FieldType() Type { return "error_log" }

// ErrorLogID identifies a row of error_logs.
type ErrorLogID = FieldID[ErrorLogKind]
