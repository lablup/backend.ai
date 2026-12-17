// Package storageproxyclient is the client of the Storage Proxy api (BEP-1100) that the vfolder
// Machine uses as its StorageProxy. The app builds it from the Storage Proxies of the worker config
// and injects it; the Machine keeps the interface and the fake.
//
// Requests. CreateFolder, CloneFolder and PurgeFolder sign the request with the highest version of
// the worker keys of the Storage Proxy (`domain/storageproxy`) and send it with the component token.
// A volume no configured Storage Proxy serves is an error. The api answers 202 with the operation
// id, the attempt and the heartbeat of the Storage Proxy worker, and the client checks all three.
// A 400 is a failed status with CodeRejected, which is not asked again. A 404 (the Storage Proxy does
// not own the volume) is an error, retried by the requester: it is a configuration to fix.
//
// States. ListOperations reads the states through listOperations and verifies each with VerifyState:
// the operation asked, this Storage Proxy and the volume of its query, signed with a worker key. A
// state that does not verify is the Err of its own Listing, never a report; so is the failure of one
// Storage Proxy for its operations. A state of an attempt older than the one saved is left out, and a
// state of a newer attempt is adopted. A succeeded create or clone with no relative path is a failed
// status with vfolder.CodePathMissing, not an error to retry.
//
// Attempts. The attempt state of an operation (vfolder.Attempt: the number, the expiry of the
// request, a dead mark, whether the Storage Proxy has answered, the failures in a row and the next
// time) is kept in the AttemptStore, which the app backs with the database. It is written before the
// request is sent, so a restart resumes from it and never starts again from attempt 1 next to a newer
// attempt; an operation with no state was never requested. The store is the only memory: the Client
// reads it for each call. An older attempt never replaces a newer one in it.
//
// The next attempt is requested only when the attempt is dead:
//   - the state is failed with a code the next attempt fixes (unknown_key_version, interrupted,
//     superseded: what the Storage Proxy worker writes). It is dead at once, and the next attempt is
//     not before the backoff: RetryBase after the first failure in a row, doubled each time, at most
//     RetryMax. Any other code is final: it is reported, and a request made after it takes the next
//     attempt;
//   - the request is gone: it has expired, no state claims it, and the heartbeat of the Storage
//     Proxy worker is later than the expiry by HeartbeatMargin (two HeartbeatIntervals), so the
//     worker was alive after it and did not run it. A worker that is down keeps the operation waiting.
//
// While an attempt is not dead, a request of the operation sends the same bytes again, with the
// expiry saved (the expiry is estimated only for a new attempt), and a 409 on the file name is taken
// as the request existing: the attempt does not advance. An attempt the Storage Proxy has not
// answered (a lost answer, a network error) is Unconfirmed: the poll returns a Listing to Resend
// until it is answered. A Listing to Resend is requested again by the Machine.
//
// Keys. The worker keys are read again after KeyRefresh. A read that fails keeps the keys in use and
// is not tried again before KeyRefresh, and a read never replaces keys read later than it began.
package storageproxyclient
