// Package loginstore is the store of the login of core (BEP-1101): what the login reads and writes
// before the requester is known. It makes no gate decision and records no audit entry; the login
// history rows are its record.
//
//   - A read runs as pipeline.ReadPublic on the primary: the instances (`auth_providers`), the
//     facts of a user, a challenge that is not used up, the active sessions, and the session of a
//     cookie for the authenticator.
//   - A write runs as pipeline.WriteAsWorker: the challenges (`login_challenges`), the history row of
//     a failed login, the end of a login (the new password, the sessions to end, the limit of
//     concurrent sessions, the session and its history row, in one transaction with the user row
//     locked), the logout and the last access of a session. A challenge is found by the hash of its
//     text and the hash of the login-start cookie together, and ConsumeChallenge deletes it, so it
//     is used once.
//   - WriteAsWorker records no write position, so Complete records the position of the user after a
//     new password (writepos.Recorder), and the next read of the user sees it.
//   - The client address of a history row and of a session summary goes through the masking policy
//     of the login history.
package loginstore
