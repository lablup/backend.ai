package userstore

import "golang.org/x/crypto/bcrypt"

// Bcrypt is the login.Bcrypt of the values the v1 manager stored. v2 writes no bcrypt value.
type Bcrypt struct{}

// Match reports whether plain is the password of the bcrypt value stored. As in v1, the bytes
// past the 72nd of a password take no part.
func (Bcrypt) Match(stored, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(stored), []byte(plain)) == nil
}
