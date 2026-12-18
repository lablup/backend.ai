// Package loginsessionstore is the store of the login session that the API server uses. A login
// session is a field of its user: the row has no graph node, and every gate is decided on the
// user.
//
//   - Revoke, PartialBulkRevoke and RevokeUser set the status of active sessions to revoked and
//     write a login_history row for each in the same transaction. A session that ended already is
//     returned as it is. The row stores the client address of the request as the client IP
//     masking policy of the login history, else the default one, makes of it. Each locks the row
//     of the user (`FOR SHARE`) before the sessions, so RevokeUser of a user that does not exist is
//     NotFound, not an empty list.
//   - Get-less: the searches read after the read of the user, or the global read of the sessions.
//     The token hash column is not read by any query.
package loginsessionstore
