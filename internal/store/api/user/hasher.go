package userstore

import "golang.org/x/crypto/bcrypt"

// BcryptHasher is the user.PasswordHasher that hashes a password with bcrypt at its default
// cost.
type BcryptHasher struct{}

// Hash returns the bcrypt hash of plain.
func (BcryptHasher) Hash(plain string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}
