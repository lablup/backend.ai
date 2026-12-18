// Package loginfailure holds the rule of the login block: how many failed logins of a key block it
// and for how long. A credential failure is counted by the instance slug, the entered name and the
// client address, a second factor failure by the user and the client address (BEP-1101). It does not
// open a transaction or run SQL.
package loginfailure
