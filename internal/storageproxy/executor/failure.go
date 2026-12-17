package executor

import (
	"context"
	"errors"
	"io/fs"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// deleteExpired marks a request that expired before its claim: it is deleted, not reported. It is
// not an error code of a state.
const deleteExpired = "delete_expired"

// This file is the one place of the executor that tells errors apart with errors.Is and
// errors.As (the error boundary of .golangci.yml): why a request failed its verification, why
// an operation failed, and whether a file is missing.

// verifyFailure returns the error code and the message of a request that failed Verify.
func verifyFailure(err error) (code, msg string) {
	switch {
	case errors.Is(err, storageproxy.ErrExpired):
		return deleteExpired, ""
	case errors.Is(err, storageproxy.ErrBadSignature):
		return storageproxy.CodeBadSignature, "the HMAC of the request does not match"
	case errors.Is(err, storageproxy.ErrTTLTooLong):
		return storageproxy.CodeTTLTooLong, err.Error()
	}
	return storageproxy.CodeInternal, err.Error()
}

// runFailure returns the error code and the message of an operation that failed. An operation that
// was cancelled is interrupted.
func runFailure(err error) (code, msg string) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return storageproxy.CodeInterrupted, "the Storage Proxy worker stopped before the operation finished"
	}
	var f *volume.Failure
	if errors.As(err, &f) {
		return f.Code, f.Error()
	}
	return storageproxy.CodeInternal, err.Error()
}

// isNotExist reports whether err says that a file does not exist.
func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }
