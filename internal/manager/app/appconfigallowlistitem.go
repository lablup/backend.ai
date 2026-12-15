package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	appconfigallowlistitemsrest "github.com/lablup/backend.ai/internal/api/rest/appconfigallowlistitems"
	"github.com/lablup/backend.ai/internal/api/validate"
	appconfigstore "github.com/lablup/backend.ai/internal/store/api/appconfig"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// appConfigAllowListItemSlot is the slot of the app config allow list item (REST tag appconfigallowlistitems).
type appConfigAllowListItemSlot struct {
	emptySlot
	store *appconfigstore.AllowListStore
}

func (s *appConfigAllowListItemSlot) build(d storeDeps) error {
	store, err := appconfigstore.NewAllowList(appconfigstore.Deps{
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

func (s *appConfigAllowListItemSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	appconfigallowlistitemsrest.Mount(mux, baseURL, s.store, v)
}

func (s *appConfigAllowListItemSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the app config allow list item store is not built")
	}
	r.UseAppConfigAllowListItems(s.store)
	return nil
}
