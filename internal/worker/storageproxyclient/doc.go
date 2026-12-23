// Package storageproxyclient is the client of the Storage Proxy api (BEP-1100) that the vfolder
// Machine uses as its StorageProxy. The app builds it from the Storage Proxies of the worker config
// and injects it; the Machine keeps the interface and the fake.
//
// Requests. CreateFolder, CloneFolder, PurgeFolder, CreateUserDirectory and RefreshUsage sign the request with
// the highest version of the worker keys of the Storage Proxy (`domain/storageproxy`) and send it
// with the component token. A volume no configured Storage Proxy serves is an error. The api
// answers 202 with the operation id, the attempt and the heartbeat of the Storage Proxy worker, and
// the client checks all three. A 400 is a failed status with CodeRejected and its attempt is dead,
// as for a final failed state: a request made after the owner reset the operation is the next
// attempt. A 404 (the Storage Proxy does not own the volume) is an error, retried by the requester:
// it is a configuration to fix.
//
// Files. ReadFile reads one file of a vfolder with the component token and no signature. A Storage
// Proxy that cannot be reached, refuses the token or does not serve the volume is the error; a
// call that times out, a file that is missing, refused or too large, and any other failed answer,
// is the state of the content.
//
// Usage. RefreshUsage requests the computation of the usage of a volume, as the other requests do,
// and ReadUsage reads the usage file and verifies it with VerifyUsage (BEP-1100). LastAnswer says
// whether the last call to the Storage Proxy of a volume got an answer, so a pass over many volumes
// can leave the ones of a silent Storage Proxy.
//
// States. ListOperations reads the states through listOperations and verifies each with
// VerifyState: the operation asked, this Storage Proxy and the volume of its query, signed with a
// worker key. A state that does not verify is the Err of its own Listing, never a report; so is the
// failure of one Storage Proxy for its operations. A state of an attempt older than the one saved
// is left out, and a state of a newer attempt, requested by another Client, is adopted and saved
// with an estimated expiry (now plus the request ttl). A succeeded create or clone with no relative
// path is a failed status with vfolder.CodePathMissing, not an error to retry.
//
// Attempts. The attempt state of an operation (vfolder.Attempt: the number, the expiry of the
// request, a dead mark, whether the Storage Proxy has answered, the failures of the operation,
// which never go down, and the next time) is kept in the AttemptStore, which the app backs with the
// database. It is written before the request is sent, so a restart resumes from it and never starts
// again from attempt 1 next to a newer attempt; an operation with no state was never requested. The
// store is the only memory: the Client reads it for each call, and New requires it. The first state
// of an attempt is written with StartAttempt, a compare-and-set that wins only when the stored
// attempt is older (N when this is N+1), so of two Clients that plan one attempt only one writes
// its expiry: the other reads the row and sends the stored attempt with its stored expiry (the same
// bytes), or sends nothing when that attempt is confirmed or dead. Later updates of the attempt
// (SaveAttempt) never change the expiry.
//
// The next attempt is requested only when the attempt is dead:
//   - the state is failed with a code the next attempt fixes (unknown_key_version, interrupted,
//     superseded, expired: what the Storage Proxy worker writes). It is dead at once, and the next
//     attempt is not before the backoff: RetryBase after the first failure, doubled each time, at
//     most RetryMax. Any other code is final: it is reported, and a request made after it takes the
//     next attempt;
//   - the request is gone: it has expired, no state claims it, and the heartbeat of the Storage
//     Proxy worker is later than the expiry by HeartbeatMargin (two HeartbeatIntervals, at least
//     one), so the worker was alive after it and did not run it. A worker that is down keeps the
//     operation waiting. The Storage Proxy worker checks the expiry again after it claims a request
//     and writes `failed` with `expired` for one past it, so a request it runs is never one the
//     Client has taken as left unrun.
//
// An `expired` state after the claim is a failure the next attempt fixes: it counts as a failure
// and the next attempt waits for the backoff. A request that expired before the claim has no state,
// since the Storage Proxy worker deletes it, and it is dead as a request that is gone, which counts
// no failure and has no backoff.
//
// A running attempt whose worker lost its lease is not dead to the Client: it relies on the Storage
// Proxy worker to write the failed state with `interrupted`, which the next attempt then follows.
//
// While an attempt is not dead, a request of the operation sends the same request again, with the
// expiry saved (the expiry is estimated only for a new attempt). The bytes are the same while the
// signing key version is: after the version changes, the resend has other bytes, and the Storage
// Proxy answers 409 on the file name, which is taken as the request existing: the attempt does not
// advance. An attempt the Storage Proxy has not answered (a lost answer, a network error) is
// Unconfirmed: the poll returns a Listing to Resend until it is answered. A Listing to Resend is
// requested again by the Machine, and by the volume usage job for a usage computation; it carries
// the failed state that caused it, when there is one.
//
// Keys. The worker keys are read again after KeyRefresh. A read that fails keeps the keys in use
// and is not tried again before KeyRefresh, and a read never replaces keys read later than it
// began.
package storageproxyclient
