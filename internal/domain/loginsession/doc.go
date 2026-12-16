// Package loginsession holds the types and the pure rules of the login session: the row of
// login_sessions as the layers see it and the operations the gate decides.
//
// A login session is a field of its user, not an entity: whoever may read the user may read its
// sessions, and whoever may update the user may revoke them. The token hash is never read. It
// does not open a transaction or run SQL. It imports internal/domain/{entity,query,errcode,rbac}
// only.
package loginsession
