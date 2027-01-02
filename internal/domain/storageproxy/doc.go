// Package storageproxy holds the contract of the Storage Proxy operation requests
// (BEP-1100): the request file the Storage Proxy api writes to `.bai/requests/` and the
// Storage Proxy worker reads, the state file the worker writes to `.bai/state/`, the
// heartbeat file, the normalization of a request and of a state, the HMAC with the worker
// key and the expiry check.
//
// A request file and a state file are named `<operation id>.<attempt>` (FileName,
// ParseFileName). ParseOperationID gives the format of an operation id and its parts. The
// operation id contains `:` and the volume name is made of `[A-Za-z0-9_-]`, so the request and
// state files live on POSIX volumes (vfs, NFS, CephFS), not on a file system that forbids `:`.
// The HMAC covers the whole normalized body: Request.Canonical and OperationState.Canonical
// write every field, in the order of the struct, with a zero value for a field the operation
// does not use, so the key order and the spelling of the sent JSON do not change the bytes that
// are signed. The body carries the key version (KeyVersion); a Verifier holds the key of every
// accepted version and picks the one of the body. A request with a version the Verifier does not
// hold is not run; the Storage Proxy worker reports it as a `failed` state, signed with its
// current key.
//
// The Manager worker signs a request with Sign, and the Storage Proxy worker signs a state with
// SignState under a context other than the request one. Each verifies the other's file with
// Verifier.Verify and Verifier.VerifyState. Verify takes the file name: a file whose name is not
// the signed operation id and attempt is rejected, and so is an expiry later than
// Options.MaxRequestTTL from now. VerifyState takes ExpectedState: the FileID is the one the
// Manager requested, not read from the response, and the state must carry the storage proxy id
// and the volume of that request. A state with a wrong HMAC is an error and never `succeeded`.
// The Storage Proxy api has no key: it checks the form of a body with Parser.ParseRequest and
// passes a state through unchanged with Parser.ParseState.
//
// The usage file of a volume (`.bai/usage/usage.json`, UsageFileName) holds the bytes of each
// quota scope (Usage). The Storage Proxy worker signs it with SignUsage under its own context, and
// the Manager worker verifies it with Verifier.VerifyUsage against ExpectedUsage, the Storage Proxy
// and the volume it asked. A file has at most MaxUsageScopes quota scopes and MaxUsageSize bytes.
// The api passes it through unparsed (`readUsage`). UsageOperationID names a computation
// `refresh_usage:<volume name>:<time>`.
//
// Resubmission, which the Storage Proxy api answers. The unit is the file name
// `<operation id>.<attempt>`:
//
//   - The same bytes under a file name that exists are accepted again (202), even when the
//     operation has a state file, and the operation is not run again.
//   - Other bytes under a file name that exists are a conflict (409, NewRequestConflict).
//   - A new attempt number is a new file and is accepted.
//   - A storage proxy id that is not the one of the Storage Proxy is a conflict with its own
//     error code (409, NewTargetMismatch).
//
// The caller reads a file through io.LimitReader(r, Parser.MaxFileSize()+1) and passes the bytes.
// The package does not read or write a file, open a connection or read the clock: the
// caller passes the bytes, the key and the current time. It imports the standard library,
// github.com/google/uuid, internal/domain/entity and internal/domain/errcode only.
// Signing is here and not in service/: it is pure functions of bytes, keys and time, and both
// the Manager worker and the Storage Proxy binaries import it.
package storageproxy
