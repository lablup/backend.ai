// Package loginfailurestore is the store of the failed logins that the login path uses before the
// requester is known, with no gate decision and no audit entry, and that a TOTP change of a
// signed-in user uses, whose check is decided by the READ of that user. A row is one key with the
// count of its failures and the time the count is forgotten (`login_failures`). The key of a
// credential failure is the instance slug, the entered name and the client address; the key of a
// second factor failure is the user and the client address (loginfailure.Key).
//
//   - Check returns loginfailure.ErrBlocked while the count of a key is the allowed count or
//     more and has not expired.
//   - CheckOwn is Check of the second factor key of a signed-in user. It is Forbidden for the key
//     of another user, except for a superadmin, and for a user that does not hold the READ of
//     itself.
//   - RecordFailure counts one failed login of a key. The block starts at the failure that
//     reaches the allowed count and lasts the block duration. A failure of a blocked key does
//     not extend it. An expired count starts again at 1.
//   - Clear forgets the count of a key after a login that succeeded.
//
// Check runs as pipeline.ReadPublic on the primary. CheckOwn runs as pipeline.Read on the primary,
// with the READ of the user (SelfOnly). RecordFailure and Clear run as pipeline.WriteAsWorker, each
// in its own transaction, also for a signed-in user: a rejected change of its TOTP rolls back, and
// the count has to stay.
//
// The admin clearing of a user is `userstore.Store.UnblockLogin`.
package loginfailurestore
