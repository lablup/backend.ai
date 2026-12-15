package userstore

// HashWithSalt exposes the hash of a fixed salt to the tests.
func HashWithSalt(plain string, salt []byte) (string, error) { return hashWithSalt(plain, salt) }
