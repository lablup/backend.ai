// Package storageproxy holds the contract of the Storage Proxy operation requests
// (BEP-1100): the request file the Storage Proxy api writes to `.bai/requests/` and the
// Storage Proxy worker reads, the state file the worker writes to `.bai/state/`, the
// heartbeat file, the normalization of a request and of a state, the HMAC with the worker
// key and the expiry check.
//
// A request file is named `<operation id>.<attempt>` (FileName, ParseFileName). Its HMAC
// covers the whole normalized request body: Request.Canonical writes every field, in the
// order of the struct, with a zero value for a field the operation does not use, so the
// key order and the spelling of the sent JSON do not change the bytes that are signed.
// The Manager worker signs with Sign, and the Storage Proxy worker checks with Verifier.Verify.
// Both hold the same worker key and no other process does.
//
// The Storage Proxy worker signs every state file with the same key (SignState), under a
// context other than the request one, over the canonical state: every field of
// OperationState. The Manager worker reads it with Verifier.VerifyState; a state with a wrong
// HMAC is an error and never `succeeded`. The Storage Proxy api passes the state through
// unchanged (Options.ParseState checks the form only).
//
// The package does not read or write a file, open a connection or read the clock: the
// caller passes the bytes, the key and the current time. It imports the standard library
// and github.com/google/uuid only.
package storageproxy
