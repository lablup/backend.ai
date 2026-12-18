// Package loginfailure holds the rule of the login block: how many failed logins of a key block it
// and for how long. A credential failure is counted by the instance slug, the entered name and the
// client address, a second factor failure by the user and the client address (BEP-1101). The entered
// name is in lower case and NFKC and at most 256 characters (the queries of the store). A credential key
// has the user once the name is known to belong to one, so the unblock of the user deletes it. It does not
// open a transaction or run SQL.
package loginfailure
