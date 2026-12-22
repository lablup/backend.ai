// Package usertokenstore is the store of the user tokens that the API server uses (BEP-1093). A
// token is a field of its user: the row has no graph node, and every gate is decided on the user.
//
//   - Issue inserts a token for the user with an email and returns the plain token once. The
//     database holds the SHA-256 hash of the secret only. It runs outside a request (the admin
//     command) as the worker (pipeline.WriteAsWorker), so it asks no gate and writes no audit
//     entry. The lock of the user row, the check that the user is active and the insert are one
//     transaction.
//   - Lookup reads the credential of a token row and its user for the authenticator, on the
//     primary, so a revoke applies to the next request. Touch records the last use unless it was
//     recorded in the given interval.
//   - Revoke sets revoked_at of an active token. A token that is revoked already is returned as
//     it is. The gate is the UPDATE of its user.
//   - The searches read after the read of the user, or the global read of the tokens. The token
//     hash column is read by Lookup only.
package usertokenstore
