package entity

// UserTokenKind is the field kind of a row of user_tokens. The owner of a row is the user the
// token authenticates.
type UserTokenKind struct{}

// FieldType returns "user_token".
func (UserTokenKind) FieldType() Type { return "user_token" }

// UserTokenID identifies a row of user_tokens.
type UserTokenID = FieldID[UserTokenKind]
