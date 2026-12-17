// Package storageproxyclient is the client of the Storage Proxy api (BEP-1100) that the vfolder
// Machine uses as its StorageProxy. The app builds it from the Storage Proxies of the worker config
// and injects it; the Machine keeps the interface and the fake.
//
// Requests. CreateFolder, CloneFolder and PurgeFolder sign the request with the highest version of
// the worker keys of the Storage Proxy (`domain/storageproxy`) and send it with the component token.
// A volume no configured Storage Proxy serves is an error. The api answers 202 with the operation
// id, the attempt and the heartbeat of the Storage Proxy worker, and the client checks all three.
// A 400 or 404 is a failed status with CodeRejected, which is not asked again.
//
// States. ListOperations reads the states through listOperations and verifies each with VerifyState:
// the operation asked, this Storage Proxy and the volume of its query, signed with a worker key. A
// state that does not verify is the Err of its own Listing, never a report; so is the failure of one
// Storage Proxy for its operations. A state of an attempt older than the one remembered is left
// out, and a state of a newer attempt is adopted.
//
// Attempts. The client asks for the next attempt number only when the attempt is known dead:
//   - the state is failed with a code the next attempt fixes (CodeUnknownKeyVersion,
//     CodeInterrupted, CodeSuperseded, CodeStorageUnavailable). Any other code is final and is
//     reported as failed, and a request made after it takes the next attempt;
//   - the request is gone: it has expired, no state claims it, and the heartbeat of the Storage
//     Proxy worker is later than the expiry, so the worker was alive after it and did not run it. A
//     worker that is down keeps the operation waiting until its heartbeat returns.
//
// While an attempt is not known dead, a request of the operation sends the same bytes again (the
// expiry is the one of the first send) and a 409 on the file name is taken as the request
// existing: the attempt does not advance. The memory of an operation ends at a final state. After
// a restart the memory is empty: ListOperations asks for a Resend of an operation with no state,
// and the request sent again meets 409 or 202. A Listing to Resend is requested again by the Machine.
package storageproxyclient
