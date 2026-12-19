// Package ldapclientservice is the LDAP client of the login method ldap (BEP-1101). It wraps the
// LDAP library around a connection the plugin opened, so the plugin dials through its `Env` and
// imports no library. `New` returns the Directory the assembly gives to `ldap.Provider`.
//
//   - Wrap makes a Conn over the connection: StartTLS, Bind, Search and Close.
//   - Bind returns false for a bind the directory refuses (invalid credentials, unwilling to
//     perform, inappropriate authentication) and an error for any other failure.
//   - Search returns the entries by DN with their raw attribute values. An answer cut by the size
//     limit is the entries it got.
//
// The signatures use the types of the standard library only, since a service imports only
// `domain` (depguard rule `service`) and so cannot name the interface of the plugin; the
// assembly checks that this type satisfies it at compile time.
package ldapclientservice
