// Package login holds the types and the pure rules of the login of core (BEP-1101): the
// LoginStep and the cookies a login answers with, the one-time secrets (the challenge, the login-start
// cookie and the session token) and their hashes, the options of the lifetimes, the password
// check of the built-in password method, the redirect login (the callback, the logout and the
// addresses it returns to), the rule that decides the step after a verified credential, and the
// second factor: whether a login asks for it (the user's TOTP enrollment, the instance setting,
// the ACR allow list), the TOTP key, the otpauth URI, the code check with its time window and the
// step that is used once, and the verdict of a verification. It does not open a transaction or run
// SQL. It imports internal/domain/{entity, errcode, entityext, rbac} only.
package login
