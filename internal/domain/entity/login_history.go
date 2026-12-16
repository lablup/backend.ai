package entity

// LoginHistoryKind is the field kind of a row of login_history. The owner of a row is the user
// who tried to log in.
type LoginHistoryKind struct{}

// FieldType returns "login_history".
func (LoginHistoryKind) FieldType() Type { return "login_history" }

// LoginHistoryID identifies a row of login_history.
type LoginHistoryID = FieldID[LoginHistoryKind]
