package volume

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// This file is an error boundary (.golangci.yml): the one place of the package that tells errors
// apart with errors.Is. The other files ask IsNotExist, IsExist and IsPermission.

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
	if IsPermission(err) {
		return Fail(storageproxy.CodePermissionDenied, op, err)
	}
	return Fail(storageproxy.CodeInternal, op, err)
}

// isWouldBlock reports whether err says that a lock is held by another process.
func isWouldBlock(err error) bool { return errors.Is(err, syscall.EWOULDBLOCK) }

// IsNotExist reports whether err says that a file does not exist.
func IsNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// IsExist reports whether err says that a file exists.
func IsExist(err error) bool { return errors.Is(err, fs.ErrExist) }

// IsPermission reports whether err says that the permission is denied.
func IsPermission(err error) bool { return errors.Is(err, fs.ErrPermission) }
