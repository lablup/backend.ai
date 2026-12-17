package storageproxy

import "github.com/lablup/backend.ai/internal/domain/errcode"

// NewRequestConflict is the error of a request whose file name already holds other bytes. Its
// code is `storage-proxy-request_create_conflict`, and the api answers 409.
func NewRequestConflict() *errcode.Error {
	return errcode.NewSystem("storage-proxy-request", errcode.Create, errcode.Conflict)
}

// NewProxyIDMismatch is the error of a request whose storage proxy id is not the one of the
// Storage Proxy that took it. Its code is `storage-proxy-id_create_conflict`, and the api
// answers 409.
func NewProxyIDMismatch() *errcode.Error {
	return errcode.NewSystem("storage-proxy-id", errcode.Create, errcode.Conflict)
}
