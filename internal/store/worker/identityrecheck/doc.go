// Package workeridentityrecheck is the store of the recheck of the external identities of the
// worker (`worker/identityrecheck`).
//
//   - Claim takes the identities whose recheck is due with FOR UPDATE SKIP LOCKED and moves
//     their rechecked_at, so a pass does not take an identity again before the interval passes.
//     The refresh token and the secret of the instance are decrypted.
//   - Confirm, CountUnavailable and ReplaceToken write what the answer of the IdP says.
//     ReplaceToken stores a new refresh token only while the stored value is the one Claim read.
//   - Revoke revokes the login sessions and the tokens of the user in one transaction (the user
//     row first, then the sessions, then the tokens) and writes one revoked_by_admin history
//     row for the sessions (the result enum has no value for a recheck, so `fail_reason` tells the
//     cause).
//
// The writes are static SQL: the worker has no acting user and no gate decision.
package workeridentityrecheck
