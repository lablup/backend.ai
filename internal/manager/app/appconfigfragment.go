package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	appconfigfragmentsrest "github.com/lablup/backend.ai/internal/api/rest/appconfigfragments"
	"github.com/lablup/backend.ai/internal/api/validate"
	appconfigstore "github.com/lablup/backend.ai/internal/store/api/appconfig"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// appConfigFragmentSlot is the slot of the app config fragment (REST tag appconfigfragments).
type appConfigFragmentSlot struct {
	emptySlot
	store *appconfigstore.FragmentStore
}

func (s *appConfigFragmentSlot) build(d storeDeps) error {
	store, err := appconfigstore.NewFragment(appconfigstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *appConfigFragmentSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	appconfigfragmentsrest.Mount(mux, baseURL, s.store, v)
}

func (s *appConfigFragmentSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the app config fragment store is not built")
	}
	r.UseAppConfigFragments(s.store)
	return nil
}
