package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	projectusagebucketsrest "github.com/lablup/backend.ai/internal/api/rest/projectusagebuckets"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	usagebucketstore "github.com/lablup/backend.ai/internal/store/api/usagebucket"
)

// projectUsageBucketSlot is the slot of the ProjectUsageBucket (REST tag projectusagebuckets).
type projectUsageBucketSlot struct {
	emptySlot
	store *usagebucketstore.Store
}

func (s *projectUsageBucketSlot) build(d storeDeps) error {
	store, err := usagebucketstore.New(usagebucket.KindProject, usagebucketstore.Deps{Pools: d.pools, Gate: d.gate, Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *projectUsageBucketSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	projectusagebucketsrest.Mount(mux, baseURL, s.store, v)
}

func (s *projectUsageBucketSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the project usage bucket store is not built")
	}
	r.UseProjectUsageBuckets(s.store)
	return nil
}
