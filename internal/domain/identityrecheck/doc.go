// Package identityrecheck is the rule of the recheck of an external identity (BEP-1101): what the
// answer of the IdP does to the sessions and tokens of the user. The job that asks the IdP is
// `worker/identityrecheck`, and its store is `store/worker/identityrecheck`.
//
//   - Target is an identity claimed for a recheck, with the decrypted refresh token and the
//     stored form of it (the old value of a replacement).
//   - Answer is what the IdP said: active, revoked, unavailable, or undecided.
//   - Decide returns the Action for an Answer: an unavailable answer revokes at the limit-th one in
//     a row and counts before that; undecided writes nothing.
//   - Revoked is what a revoke ended.
//
// It imports `domain` and the standard library only (depguard rule `domain`).
package identityrecheck
