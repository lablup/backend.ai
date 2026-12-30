// Package workeraccesslogin is the store of the deletion of the access logins of the apps that can
// no longer be used (BEP-1092), on `ingress_access_logins`.
//
//   - DeleteExpiredCodes deletes logins whose one-time code expired without becoming an app
//     cookie. A login with an app cookie has no code and is not one of them.
//   - SweepEndedSessionLogins reads the next logins in id order and deletes those whose login
//     session has ended.
//
// Both skip a row that another transaction holds. The clock is the one given, the process clock
// that also issued the code; the database clock is not used. No error holds a value of a row.
package workeraccesslogin
