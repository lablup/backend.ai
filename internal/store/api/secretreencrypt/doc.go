// Package secretreencryptstore is the store of the re-encryption of the stored secrets
// (BEP-1065) that the API server and the admin command use.
//
//   - Status counts the stored values of every secret column per provider and key id: a
//     pipeline.Reader with the global READ, which a superadmin and a monitor pass.
//   - Reencrypt encrypts every value again through the write provider of the pool. One chunk of
//     rows is one pipeline.Writer that only a superadmin passes, so a pass is many
//     transactions and an interrupted pass is continued by running it again.
//   - Runner is the same pass with no acting user, for the admin command: it does not ask a
//     gate and records no audit entry.
//
// The columns are listed in targets (targets.go). A value is written back with an UPDATE that
// holds only while the stored value is still the one the pass read.
package secretreencryptstore
