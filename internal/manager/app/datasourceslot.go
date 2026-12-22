package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	datasourcesrest "github.com/lablup/backend.ai/internal/api/rest/datasources"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// dataSourceSlot is the slot of the data sources (REST tag data-sources).
type dataSourceSlot struct {
	emptySlot
	store *datasourcestore.Store
}

func (s *dataSourceSlot) build(d storeDeps) error {
	registry, err := dataSourceRegistry()
	if err != nil {
		return err
	}
	store, err := newDataSourceStore(datasourcestore.Deps{Pools: d.pools, Gate: d.gate, Audit: audit.New(), Graph: graph.New(), Positions: d.positions, Secrets: d.secrets}, registry)
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *dataSourceSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	datasourcesrest.Mount(mux, baseURL, s.store, v)
}

func (s *dataSourceSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the data source store is not built")
	}
	r.UseDataSources(s.store)
	return nil
}
