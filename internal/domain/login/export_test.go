package login

// VerifyPasswordSpend is verifyPassword.
func VerifyPasswordSpend(stored, plain string, bc Bcrypt) (match, spend bool) {
	return verifyPassword(stored, plain, bc)
}
