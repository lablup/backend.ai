package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	metricchartsrest "github.com/lablup/backend.ai/internal/api/rest/metriccharts"
	"github.com/lablup/backend.ai/internal/api/validate"
	metricchartservice "github.com/lablup/backend.ai/internal/service/metricchart"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	metricchartstore "github.com/lablup/backend.ai/internal/store/api/metricchart"
)

// metricChartSlot is the slot of the MetricChart (REST tag metric-charts).
type metricChartSlot struct {
	emptySlot
	store *metricchartstore.Store
}

func (s *metricChartSlot) build(d storeDeps) error {
	store, err := metricchartstore.New(metricchartstore.Deps{
		Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions, Queries: metricchartservice.Checker{},
	}, metricchartstore.Options{MaxPerUser: d.maxMetricCharts})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *metricChartSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	metricchartsrest.Mount(mux, baseURL, s.store, v)
}

func (s *metricChartSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the metric chart store is not built")
	}
	r.UseMetricCharts(s.store)
	return nil
}
