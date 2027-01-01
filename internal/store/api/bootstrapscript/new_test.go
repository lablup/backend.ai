package bootstrapscriptstore_test

import (
	"testing"

	bootstrapscriptstore "github.com/lablup/backend.ai/internal/store/api/bootstrapscript"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func TestNewBuildsTheSearchSpecs(t *testing.T) {
	_, err := bootstrapscriptstore.New(bootstrapscriptstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
}
