package sessiongroupstore_test

import (
	"testing"

	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessiongroupstore "github.com/lablup/backend.ai/internal/store/api/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func TestNewBuildsTheSearchSpec(t *testing.T) {
	_, err := sessiongroupstore.New(sessiongroupstore.Deps{
		Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit: dropAudit{}, Graph: graph.New(), Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
}
