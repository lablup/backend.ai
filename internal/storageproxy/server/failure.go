package server

import (
	"errors"
	"io/fs"
)

// This file is an error boundary (.golangci.yml): the one place of the server that tells errors
// apart with errors.Is.

// isNotExist reports whether err says that a file does not exist.
func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }
