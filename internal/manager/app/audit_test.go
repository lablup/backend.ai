package app

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

func TestStoresAreNotBuiltWithoutAnAuditRecorder(t *testing.T) {
	t.Parallel()
	// wake is a nil *wakeup.Notifier; held by the Waker interface it is not a nil interface.
	var wake *wakeup.Notifier
	_, err := newStores(storeDeps{
		env:  pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: &rbacstore.Gate{}, Positions: writepos.New()},
		wake: wake,
	})
	if err == nil || !strings.Contains(err.Error(), "Audit") {
		t.Fatalf("newStores without a recorder = %v, want an error about Audit", err)
	}
}
