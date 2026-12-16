// Package sshkey holds the types and the pure rules of the SSH key: the row of ssh_keypairs as
// the layers see it, the check of a public key and the operations the gate decides.
//
// An SSH key is a field of its user, not an entity: whoever may read the user may read its
// keys, and whoever may update the user may register, default and delete them. The private key
// column is never read. It does not open a transaction or run SQL. It imports
// internal/domain/{entity,query,errcode,rbac} only.
package sshkey
