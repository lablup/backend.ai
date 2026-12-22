package volume

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// This file is an error boundary (.golangci.yml): the one place of the package that tells errors
// apart with errors.Is. The other files ask isNotExist, isExist, isPermission, isNotEmpty, isEOF,
// isWouldBlock, isTooDeep, isCannotMove, isMountBoundary and isBusy.

// Failure is an error with the error code of a failed state.
type Failure struct {
	Code string
	Msg  string
	Err  error
}

func (f *Failure) Error() string {
	if f.Err != nil {
		return fmt.Sprintf("%s: %s: %v", f.Code, f.Msg, f.Err)
	}
	return fmt.Sprintf("%s: %s", f.Code, f.Msg)
}

// Unwrap returns the cause.
func (f *Failure) Unwrap() error { return f.Err }

// Fail returns a Failure of the code with the message and the cause.
func Fail(code, msg string, cause error) error {
	return &Failure{Code: code, Msg: msg, Err: cause}
}

// internalFailure returns the Failure of an operation that failed with err: permission_denied for
// a permission error and internal otherwise.
func internalFailure(op string, err error) error {
	if isPermission(err) {
		return Fail(storageproxy.CodePermissionDenied, op, err)
	}
	return Fail(storageproxy.CodeInternal, op, err)
}

// ErrUploadLocked is wrapped by the error of an upload that another request holds. The client
// api answers it 423, a status no errcode kind has.
var ErrUploadLocked = errors.New("the upload is locked")

// IsUploadLocked reports whether err is of an upload that another request holds.
func IsUploadLocked(err error) bool { return errors.Is(err, ErrUploadLocked) }

// isWouldBlock reports whether err says that a lock is held by another process.
func isWouldBlock(err error) bool { return errors.Is(err, syscall.EWOULDBLOCK) }

// isTooDeep reports whether err is a Failure with the code too_deep.
func isTooDeep(err error) bool {
	var f *Failure
	return errors.As(err, &f) && f.Code == storageproxy.CodeTooDeep
}

// isCannotMove reports whether err says that the permission to move a directory is denied
// (EACCES or EPERM).
func isCannotMove(err error) bool { return errors.Is(err, fs.ErrPermission) }

// isMountBoundary reports whether err says that a directory is on another file system (EXDEV) or
// busy (EBUSY), as a mount point is.
func isMountBoundary(err error) bool {
	return errors.Is(err, syscall.EXDEV) || errors.Is(err, syscall.EBUSY)
}

// isBusy reports whether err says that a directory is in use, as a mount point is.
func isBusy(err error) bool { return errors.Is(err, syscall.EBUSY) }

// isNotEmpty reports whether err says that a directory is not empty.
func isNotEmpty(err error) bool {
	return errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST)
}

// isEOF reports whether err says that a directory has no more entries.
func isEOF(err error) bool { return errors.Is(err, io.EOF) }

// isNotExist reports whether err says that a file does not exist.
func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// isExist reports whether err says that a file exists.
func isExist(err error) bool { return errors.Is(err, fs.ErrExist) }

// isPermission reports whether err says that the permission is denied.
func isPermission(err error) bool { return errors.Is(err, fs.ErrPermission) }

// isNotSupported reports whether err says that the file system does not have the operation, as
// NFS does for a rename that replaces nothing.
func isNotSupported(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.ENOSYS)
}

// isInvalidArgument reports whether err says EINVAL, as a rename of a directory into itself does.
func isInvalidArgument(err error) bool { return errors.Is(err, syscall.EINVAL) }

// isCrossDevice reports whether err says that two paths are on different file systems.
func isCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// isNameTooLong reports whether err says that a name is too long.
func isNameTooLong(err error) bool { return errors.Is(err, syscall.ENAMETOOLONG) }

// isNotDirectory reports whether err says that an entry is not a directory or is a link that was
// not followed.
func isNotDirectory(err error) bool {
	return errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

// isNoSpace reports whether err says that the volume or the quota is full.
func isNoSpace(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// isLinkRefused reports whether err says that a hard link cannot be made of the file: the file
// system has none, the file has too many, or the kernel protects a file of another user.
func isLinkRefused(err error) bool {
	return isNotSupported(err) || errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.EMLINK) || errors.Is(err, syscall.EPERM)
}

// isCanceled reports whether err says that the context of the request was cancelled.
func isCanceled(err error) bool { return errors.Is(err, context.Canceled) }

// isInterrupted reports whether err says that a signal interrupted a system call.
func isInterrupted(err error) bool { return errors.Is(err, syscall.EINTR) }
