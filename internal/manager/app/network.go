package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	networksrest "github.com/lablup/backend.ai/internal/api/rest/networks"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	networkstore "github.com/lablup/backend.ai/internal/store/api/network"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// networkSlot is the slot of the Network (REST tag networks): its store, the REST tag and the
// Ops of the resolver.
type networkSlot struct {
	emptySlot
	store *networkstore.Store
}

func (s *networkSlot) build(d storeDeps) error {
	st, err := networkstore.New(networkstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
		Driver:    d.networkDriver,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *networkSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	networksrest.Mount(mux, baseURL, s.store, v)
}

func (s *networkSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the network store is not built")
	}
	r.UseNetworks(s.store)
	return nil
}
