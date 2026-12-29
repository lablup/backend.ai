// Package loginfailurestore is the store of the failed logins that the login path uses before the
// requester is known: it makes no gate decision and no audit entry. A row is one key with the
// count of its failures and the time the count is forgotten (`login_failures`). The key of a
// credential failure is the instance slug, the entered name and the client address; the key of a
// second factor failure is the user and the client address (loginfailure.Key).
//
//   - Check returns loginfailure.ErrBlocked while the count of a key is the allowed count or
//     more and has not expired.
//   - RecordFailure counts one failed login of a key. The block starts at the failure that
//     reaches the allowed count and lasts the block duration. A failure of a blocked key does
//     not extend it. An expired count starts again at 1.
//   - Clear forgets the count of a key after a login that succeeded.
//
// Check runs as pipeline.ReadPublic on the primary. RecordFailure and Clear run as
// pipeline.WriteAsWorker, each in its own transaction.
//
// The admin clearing of a user is `userstore.Store.UnblockLogin`.
package loginfailurestore
