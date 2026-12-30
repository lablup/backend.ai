package storageproxy

// MaxMessageLen is the longest Message of a state, in bytes.
const MaxMessageLen = maxMessageLen

// The error codes of a failed state (OperationState.ErrorCode). The Storage Proxy worker writes them
// and the Manager worker matches them. Each is a valid error code of a state.
const (
	// CodeInvalidPath: a path of the request is not the path of a vfolder or of a user directory.
	CodeInvalidPath = "invalid_path"
	// CodePathConflict: a path of the request exists and is not a directory.
	CodePathConflict = "path_conflict"
	// CodeSourceNotFound: the source vfolder of a clone is not a directory of the volume.
	CodeSourceNotFound = "source_not_found"
	// CodeVFolderNotFound: the vfolder of a user directory does not exist.
	CodeVFolderNotFound = "vfolder_not_found"
	// CodeOwnerMismatch: a user directory that exists is owned by neither the requester nor root.
	CodeOwnerMismatch = "owner_mismatch"
	// CodePermissionDenied: the volume refused the operation.
	CodePermissionDenied = "permission_denied"
	// CodeUnsupportedFile: a vfolder holds a file that is not a file, a directory or a link.
	CodeUnsupportedFile = "unsupported_file"
	// CodeChanged: a file changed while the operation read it, so the operation stopped.
	CodeChanged = "changed_during_copy"
	// CodeTooDeep: a vfolder has directories nested deeper than the worker walks.
	CodeTooDeep = "too_deep"
	// CodePurgeStalled: a purge removed nothing for several rounds in a row, as it does when the file
	// system keeps listing entries that are gone.
	CodePurgeStalled = "purge_stalled"
	// CodeInternal: any other failure.
	CodeInternal = "internal"
	// CodeBadSignature: the HMAC of the request does not match.
	CodeBadSignature = "bad_signature"
	// CodeUnknownKeyVersion: the worker has no key of the version of the request.
	CodeUnknownKeyVersion = "unknown_key_version"
	// CodeTTLTooLong: the expiry of the request is later than the longest ttl.
	CodeTTLTooLong = "ttl_too_long"
	// CodeTargetMismatch: the request is for another Storage Proxy.
	CodeTargetMismatch = "target_mismatch"
	// CodeVolumeMismatch: the request is for another volume.
	CodeVolumeMismatch = "volume_mismatch"
	// CodeSuperseded: a later refresh of the volume replaces this one.
	CodeSuperseded = "superseded"
	// CodeInterrupted: the worker stopped before the operation finished.
	CodeInterrupted = "interrupted"
	// CodeExpired: the request expired between its verification and its claim, so the worker did not
	// run it. The next attempt follows.
	CodeExpired = "expired"
)
