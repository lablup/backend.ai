package storageproxy

import "github.com/lablup/backend.ai/internal/domain/errcode"

// The error domains of the conflicts the Storage Proxy api answers.
const (
	// RequestErrorDomain is the domain of a request file that exists with other bytes.
	RequestErrorDomain errcode.ErrorDomain = "storage-proxy-request"
	// TargetErrorDomain is the domain of a request for another Storage Proxy.
	TargetErrorDomain errcode.ErrorDomain = "storage-proxy-target"
)

// NewRequestConflict is the error of a request whose file name already holds other bytes. Its
// code is `storage-proxy-request_create_conflict`, and the api answers 409.
func NewRequestConflict() *errcode.Error {
	return errcode.NewSystem(RequestErrorDomain, errcode.Create, errcode.Conflict)
}

// NewTargetMismatch is the error of a request whose storage proxy id is not the one of the
// Storage Proxy that took it. Its code is `storage-proxy-target_create_conflict`, and the api
// answers 409.
func NewTargetMismatch() *errcode.Error {
	return errcode.NewSystem(TargetErrorDomain, errcode.Create, errcode.Conflict)
}
