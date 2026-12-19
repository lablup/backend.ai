// Package identityrecheckjob is the recheck of the external identities (BEP-1101): every period
// it asks the login method of each due identity whether the IdP still accepts the account, and
// revokes the sessions and tokens of the user when it does not. It is a routine of the worker
// (`Run`), under the lease `Name`.
//
//   - Store claims the due identities and writes what the answers say (`store/worker/identityrecheck`).
//   - Options tune the tick, the interval, the batch and the unavailable limit; they are defaults
//     of `Complete`, not config.
//   - The rule of an answer is `domain/identityrecheck.Decide`: revoked revokes, unavailable
//     counts and revokes at the limit-th in a row, undecided writes nothing.
//   - A kind without `Refresher` is claimed and skipped, and a method that does not configure
//     (a wrong setting, not an IdP that is down) is claimed and skipped with a warning: the
//     sessions of the user stay.
package identityrecheckjob
