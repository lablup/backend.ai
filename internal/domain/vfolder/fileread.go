package vfolder

// FileState is what a Storage Proxy answered to the read of a file of a vfolder.
type FileState string

// The states of a file read.
const (
	// FileRead is a file whose content was read.
	FileRead FileState = "read"
	// FileMissing is a path with no file.
	FileMissing FileState = "missing"
	// FileRefused is a file the Storage Proxy does not read: the path is not inside the vfolder or
	// goes through a link, the target is not a regular file, or the permission does not allow it.
	FileRefused FileState = "refused"
	// FileTooLarge is a file over the read limit of the Storage Proxy.
	FileTooLarge FileState = "too_large"
	// FileUnavailable is a failure that may not repeat: the folder cannot be opened or the Storage
	// Proxy failed to read.
	FileUnavailable FileState = "unavailable"
	// FileTimedOut is a read that got no answer in time: the folder may hang.
	FileTimedOut FileState = "timed_out"
)

// FileContent is the answer of a file read. Data is set for FileRead and Reason for the others.
type FileContent struct {
	State  FileState
	Data   []byte
	Reason string
}

// PathMissingMessage is the message of the 404 a Storage Proxy answers a client file request of a
// path with no file. Its other 404 has the same error code, so a reader tells them by the message.
const PathMissingMessage = "the path does not exist"
