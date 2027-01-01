package entity

// ChatConnectionKind is the field kind of a row of chat_connections. The owner of a row is the
// user who saved the connection.
type ChatConnectionKind struct{}

// FieldType returns "chat_connection".
func (ChatConnectionKind) FieldType() Type { return "chat_connection" }

// ChatConnectionID identifies a row of chat_connections.
type ChatConnectionID = FieldID[ChatConnectionKind]
