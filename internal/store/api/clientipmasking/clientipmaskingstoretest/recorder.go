// Package clientipmaskingstoretest builds the audit recorder of the API server, with the client
// IP masking policy, for the tests of other stores.
package clientipmaskingstoretest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/store/api/audit"
	clientipmaskingstore "github.com/lablup/backend.ai/internal/store/api/clientipmasking"
)

// Recorder returns the audit recorder the server builds.
func Recorder(t testing.TB) *audit.Store {
	t.Helper()
	rec, err := audit.New(clientipmaskingstore.NewAuditMasker())
	if err != nil {
		t.Fatal(err)
	}
	return rec
}
