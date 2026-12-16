package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessiongroupsrest "github.com/lablup/backend.ai/internal/api/rest/sessiongroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sessiongroupstore "github.com/lablup/backend.ai/internal/store/api/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// sessionGroupSlot is the slot of the SessionGroup (REST tag sessiongroups).
type sessionGroupSlot struct {
	emptySlot

	store *sessiongroupstore.Store
}

func (s *sessionGroupSlot) build(d storeDeps) error {
	store, err := sessiongroupstore.New(sessiongroupstore.Deps{
		Pools: d.pools, Gate: d.gate, Audit: audit.New(), Graph: graph.New(), Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *sessionGroupSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessiongroupsrest.Mount(mux, baseURL, s.store, v)
}

func (s *sessionGroupSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the session group store is not built")
	}
	r.UseSessionGroups(s.store)
	return nil
}
