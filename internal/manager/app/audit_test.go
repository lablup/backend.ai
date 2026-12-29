package app

import (
	"strings"
	"testing"

	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

func TestStoresAreNotBuiltWithoutAnAuditRecorder(t *testing.T) {
	// wake is a nil *wakeup.Notifier; held by the Waker interface it is not a nil interface.
	var wake *wakeup.Notifier
	_, err := newStores(storeDeps{
		pools: db.NewPools(nil, nil, nil, ""), gate: &rbacstore.Gate{}, positions: writepos.New(), wake: wake,
	})
	if err == nil || !strings.Contains(err.Error(), "Audit") {
		t.Fatalf("newStores without a recorder = %v, want an error about Audit", err)
	}
}
