package standard_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// keptAddress is the audit.Masker of these tests, which import no entity store.
type keptAddress struct{}

func (keptAddress) Mask(_ context.Context, _ pgx.Tx, addr netip.Addr) (*string, error) {
	v := addr.String()
	return &v, nil
}

func newRecorder(t *testing.T) *audit.Store {
	t.Helper()
	rec, err := audit.New(keptAddress{})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}
