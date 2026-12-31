package networkstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/network"
	networkstore "github.com/lablup/backend.ai/internal/store/api/network"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

func TestNewBuildsTheSearchSpec(t *testing.T) {
	s, err := networkstore.New(networkstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   &wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := networkstore.RowsOf(s).(standard.Filler[network.Network]); !ok {
		t.Error("the rows do not fill the domain of a page")
	}
}

func TestNewNeedsTheWakeup(t *testing.T) {
	_, err := networkstore.New(networkstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
	})
	if err == nil {
		t.Fatal("New without Wakeup succeeded, want an error")
	}
}
