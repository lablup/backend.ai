// Package storageproxy holds the contract of the Storage Proxy operation requests
// (BEP-1100): the request file the Storage Proxy api writes to `.bai/requests/` and the
// Storage Proxy worker reads, the state file the worker writes to `.bai/state/`, the
// heartbeat file, the normalization of a request and of a state, the HMAC with the worker
// key and the expiry check.
//
// A request file and a state file are named `<operation id>.<attempt>` (FileName,
// ParseFileName). ParseOperationID gives the format of an operation id and its parts. The HMAC
// covers the whole normalized body: Request.Canonical and OperationState.Canonical write every
// field, in the order of the struct, with a zero value for a field the operation does not use,
// so the key order and the spelling of the sent JSON do not change the bytes that are signed.
// The body carries the key version (KeyVersion); a Verifier holds the key of every accepted
// version and picks the one of the body.
//
// The Manager worker signs a request with Sign, and the Storage Proxy worker signs a state with
// SignState under a context other than the request one. Each verifies the other's file with
// Verifier.Verify and Verifier.VerifyState, which take the file name as well: a file whose name
// is not the signed operation id and attempt is rejected. A state with a wrong HMAC is an
// error and never `succeeded`. The Storage Proxy api has no key: it checks the form of a body
// with Parser.ParseRequest and passes a state through unchanged with Parser.ParseState.
//
// Resubmission, which the Storage Proxy api answers:
//
//   - The same file name with the same bytes is accepted again (202).
//   - The same file name with other bytes is a conflict (409).
//   - A request that has a state file is never run again.
//   - A retry is a new attempt number.
//
// The caller reads a file through io.LimitReader(r, Parser.MaxFileSize()+1) and passes the bytes.
// The package does not read or write a file, open a connection or read the clock: the
// caller passes the bytes, the key and the current time. It imports the standard library,
// github.com/google/uuid and internal/domain/entity only.
package storageproxy
