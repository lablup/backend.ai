// Package storageproxy holds the contract of the Storage Proxy operation requests
// (BEP-1100): the request file the Storage Proxy api writes to `.bai/requests/` and the
// Storage Proxy worker reads, the state file the worker writes to `.bai/state/`, the
// heartbeat file, the normalization of a request, the HMAC with the worker key and the
// expiry check.
//
// A request file is named `<operation id>.<attempt>` (FileName, ParseFileName). Its HMAC
// covers the whole normalized request body: Request.Canonical writes every field, in the
// order of the struct, with a zero value for a field the operation does not use, so the
// key order and the spelling of the sent JSON do not change the bytes that are signed.
// The Manager worker signs with Sign, and the Storage Proxy worker checks with Verifier.Verify.
// Both hold the same worker key and no other process does.
//
// The package does not read or write a file, open a connection or read the clock: the
// caller passes the bytes, the key and the current time. It imports the standard library
// and github.com/google/uuid only.
package storageproxy
