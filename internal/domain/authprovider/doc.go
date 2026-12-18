// Package authprovider holds the types and the pure rules of the login method instance entity
// (BEP-1101): the instance, the inputs of the operations and their checks, the rules of the
// built-in password instance and of the creation template, the merge of a secret update, the
// search input and the operations the gate decides. The entity is global: no scope owns it, and
// only a superadmin manages it (a role may be given the global permission). It does not open a
// transaction or run SQL.
package authprovider
