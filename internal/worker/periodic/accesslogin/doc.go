// Package accessloginjob deletes the access logins of the apps that can no longer be used
// (BEP-1092): a login whose one-time code expired without becoming an app cookie, and every login
// of a login session that has ended. A login with an app cookie stays while its login session is
// valid.
//
//   - A pass runs every Options.Interval on the server that holds the lease Name.
//   - It deletes at most Options.Batch rows at a time and goes on until none is left.
//   - A row that a request holds is left for the next pass. A pass that is repeated or runs beside
//     another one deletes each row once.
//   - The server that issues the codes and keeps the sessions has its own clock. The job compares
//     with its own and keeps a login for Options.ExpiryGrace after it expired.
package accessloginjob
