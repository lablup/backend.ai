package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessionmetricsrest "github.com/lablup/backend.ai/internal/api/rest/sessionmetrics"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/datasourceplugin"
	sessionmetricservice "github.com/lablup/backend.ai/internal/service/sessionmetric"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sessionmetricstore "github.com/lablup/backend.ai/internal/store/api/sessionmetric"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// sessionMetricSlot is the slot of the session metric queries (REST tag session-metrics).
type sessionMetricSlot struct {
	emptySlot
	runner *sessionmetricservice.Service
}

func (s *sessionMetricSlot) build(d storeDeps) error {
	store, err := sessionmetricstore.New(sessionmetricstore.Deps{
		Pipeline: pipeline.Env{Pools: d.pools, Gate: d.gate, Positions: d.positions},
	})
	if err != nil {
		return err
	}
	registry, err := dataSourceRegistry()
	if err != nil {
		return err
	}
	sources, err := newDataSourceStore(datasourcestore.Deps{Pools: d.pools, Gate: d.gate, Audit: audit.New(), Graph: graph.New(), Positions: d.positions, Secrets: d.secrets}, registry)
	if err != nil {
		return err
	}
	metrics, err := datasourceplugin.NewMetrics(registry)
	if err != nil {
		return err
	}
	s.runner, err = sessionmetricservice.New(
		sessionmetricservice.Deps{Store: store, Sources: sources, Metrics: metrics},
		sessionmetricservice.Options{MaxSessions: d.sessionMetricMaxSessions, MaxRewrittenBytes: d.sessionMetricMaxRewrittenBytes},
	)
	return err
}

func (s *sessionMetricSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessionmetricsrest.Mount(mux, baseURL, s.runner, v)
}

func (s *sessionMetricSlot) connect(r *resolver.Resolver) error {
	if s.runner == nil {
		return errors.New("the session metric service is not built")
	}
	r.UseSessionMetrics(s.runner)
	return nil
}
