// Package loginhistory holds the types and the pure rules of the login history: the row of
// login_history as the layers see it and the operations the gate decides.
//
// A login history row is a field of its user, written by the login and the revoke and never
// changed. The pages and the aggregate only read it. It does not open a transaction or run SQL.
// It imports internal/domain/{entity,query,errcode,rbac} only.
package loginhistory
