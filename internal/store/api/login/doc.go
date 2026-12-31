// Package loginstore is the store of the login of core (BEP-1101): what the login reads and writes
// before the requester is known. Those operations make no gate decision; the login history rows are
// their record, and a new password has the audit entry of the update of the user. The TOTP change of
// the acting user (OwnUserByID, BeginTOTP, ChangeTOTP) is the exception: a requester is known, so
// the read is a pipeline.Read with the READ of the user and the writes are pipeline.Write with the
// gate decision of the UPDATE of the user and its audit entry.
//
//   - A read runs as pipeline.ReadPublic on the primary: the instances (`auth_providers`), the
//     facts of a user, a challenge that is not used up, the active sessions, the session of a
//     cookie for the authenticator, and the session of an app cookie by its id for ext_authz.
//   - OwnUserByID reads the facts of the acting user before a TOTP change, as a pipeline.Read with
//     the READ of the user (SelfOnly): another user is Forbidden, except for a superadmin. It
//     records no audit entry.
//   - A write runs as pipeline.WriteAsWorker: the challenges (`login_challenges`), the history row of
//     a failed login, the end of a login (the new password, the sessions to end, the limit of
//     concurrent sessions, the session and its history row, in one transaction with the user row
//     locked), the logout and the last access of a session. A challenge is found by the hash of its
//     text and the hash of the login-start cookie together, and ConsumeChallenge deletes it, so it
//     is used once.
//   - RehashPassword is a pipeline.WriteAsWorker too: it replaces the hash of a password that
//     verified only while it is the hash that was read. It is no new password, so it has no audit
//     entry and leaves `need_password_change` and `password_changed_at`.
//   - Complete runs as pipeline.WriteAsLogin: its record names the user, so the pipeline records the
//     write position of the user after the commit, and a new password adds the audit entry of
//     `update_user`. A login with no new password records the position only.
//   - The TOTP of a user is in `users` (`totp_key` encrypted, `totp_activated`, `totp_last_step`). A
//     code is checked in the transaction with the user row locked, by the rule of the domain
//     (`login.TOTPVerification.Decide`), and the store writes what it decides. VerifyLoginTOTP is a
//     pipeline.WriteAsLogin (the check at a login, and the enrollment of the key of a setup step with
//     its audit entry). BeginTOTP (after the current password) and ChangeTOTP are pipeline.Write with the
//     UPDATE of the user, for the acting user; a request that acts as another user is Forbidden with a
//     `denied` audit entry (pipeline.OwnActor). The key of a setup step is `login_challenges.carry`, encrypted and tied to its row.
//   - The client address of a history row and of a session summary goes through the masking policy
//     of the login history.
package loginstore
