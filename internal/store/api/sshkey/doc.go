// Package sshkeystore is the store of the SSH key that the API server uses. An SSH key is a
// field of its user: the row has no graph node, and every gate is decided on the user.
//
//   - Create is a pipeline.Writer that asks the update of the user. The first key of a user is
//     its default.
//   - Update makes a key the default and clears the previous default in the same transaction.
//   - Purge and PartialBulkPurge delete the rows; the default key too.
//   - Get, BulkGet and the searches read after the read of the user. The private key column is
//     not read by any query.
package sshkeystore
