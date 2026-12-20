package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	userusagebucketsrest "github.com/lablup/backend.ai/internal/api/rest/userusagebuckets"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	usagebucketstore "github.com/lablup/backend.ai/internal/store/api/usagebucket"
)

// userUsageBucketSlot is the slot of the UserUsageBucket (REST tag userusagebuckets).
type userUsageBucketSlot struct {
	emptySlot
	store *usagebucketstore.Store
}

func (s *userUsageBucketSlot) build(d storeDeps) error {
	store, err := usagebucketstore.New(usagebucket.KindUser, usagebucketstore.Deps{Pools: d.pools, Gate: d.gate, Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *userUsageBucketSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	userusagebucketsrest.Mount(mux, baseURL, s.store, v)
}

func (s *userUsageBucketSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the user usage bucket store is not built")
	}
	r.UseUserUsageBuckets(s.store)
	return nil
}
