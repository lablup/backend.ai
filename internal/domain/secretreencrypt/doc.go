// Package secretreencrypt is the domain of the re-encryption of the stored secrets (BEP-1065):
// the types of the status and of the result of a pass, the tally of the key each stored value
// sits on, and the two operations.
//
// A pass encrypts the value of every secret column again through the write provider of the
// pool, under a fresh data encryption key. The columns are listed by the store that runs the
// pass, so a column joins by being listed there. A pass has no direction: the write provider of
// the config decides, and `plain` turns every value back into plaintext.
package secretreencrypt
