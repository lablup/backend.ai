// Package authprovider holds the entity type of a login method instance (BEP-1101) and the
// operations the gate decides. The entity is global: no scope owns it, and only a superadmin
// manages it (a role may be given the global permission). It does not open a transaction or
// run SQL.
package authprovider
