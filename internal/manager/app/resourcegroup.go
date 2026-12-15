package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	resourcegroupsrest "github.com/lablup/backend.ai/internal/api/rest/resourcegroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// resourceGroupSlot is the slot of the ResourceGroup (REST tag resourcegroups).
type resourceGroupSlot struct {
	emptySlot

	store *resourcegroupstore.Store
}

func (s *resourceGroupSlot) build(d storeDeps) error {
	store, err := resourcegroupstore.New(resourcegroupstore.Deps{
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

func (s *resourceGroupSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	resourcegroupsrest.Mount(mux, baseURL, resourcegroupapi.Stores{ResourceGroups: s.store}, v)
}

func (s *resourceGroupSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the resource group store is not built")
	}
	r.UseResourceGroups(s.store)
	return nil
}
