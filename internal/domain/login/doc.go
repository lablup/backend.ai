// Package login holds the types and the pure rules of the login of core (BEP-1101): the
// LoginStep and the cookies a login answers with, the one-time secrets (the challenge, the login-start
// cookie and the session token) and their hashes, the options of the lifetimes, the password
// check of the built-in password method, and the rule that decides the step after a verified
// credential. It does not open a transaction or run SQL. It imports internal/domain/{entity,
// errcode,entityext} only.
package login
