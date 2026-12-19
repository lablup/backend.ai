// Package ldap is the credential method of the kind ldap (BEP-1101). It binds with the service
// account, finds the entry of the entered name, and binds as the entry with the entered
// password. The subject of the Assertion is the immutable id of the entry: `entryUUID`
// (OpenLDAP) or `objectGUID` (Active Directory). Refresh asks the directory whether the entry
// still exists and is active.
//
// Every connection is opened through authplugin.Env.Dialer and is TLS: ldaps:// connects with
// TLS, ldap:// connects and upgrades with StartTLS before any bind. A password is never sent
// without TLS.
//
// It imports internal/authplugin and domain/entityext (depguard rule `authplugin`). The LDAP library is
// behind the interface `Directory`, which `service/ldapclient` implements and the assembly gives to
// the Provider.
package ldap
