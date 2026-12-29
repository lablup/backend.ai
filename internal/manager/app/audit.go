package app

import (
	"github.com/lablup/backend.ai/internal/store/api/audit"
	clientipmaskingstore "github.com/lablup/backend.ai/internal/store/api/clientipmasking"
)

// newAuditRecorder builds the audit recorder of the server and of its commands: a record stores
// the client address as the client IP masking policy makes of it.
func newAuditRecorder() (*audit.Store, error) {
	return audit.New(clientipmaskingstore.NewAuditMasker())
}
