package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	agentmetricsrest "github.com/lablup/backend.ai/internal/api/rest/agentmetrics"
	sessionmetricsrest "github.com/lablup/backend.ai/internal/api/rest/sessionmetrics"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/datasourceplugin"
	metricqueryservice "github.com/lablup/backend.ai/internal/service/metricquery"
	metricquerystore "github.com/lablup/backend.ai/internal/store/api/metricquery"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// metricQuerySlot is the slot of the session and node metric queries (REST tags session-metrics
// and agent-metrics). Both share one engine.
type metricQuerySlot struct {
	emptySlot
	sessions *metricqueryservice.Sessions
	agents   *metricqueryservice.Agents
}

func (s *metricQuerySlot) build(d storeDeps) error {
	sources, err := slotOf[*dataSourceSlot](d)
	if err != nil {
		return err
	}
	store, err := metricquerystore.New(metricquerystore.Deps{
		Pipeline: pipeline.Env{Pools: d.pools, Gate: d.gate, Positions: d.positions},
		Sources:  sources.store,
	})
	if err != nil {
		return err
	}
	registry, err := dataSourceRegistry()
	if err != nil {
		return err
	}
	metrics, err := datasourceplugin.NewMetrics(registry)
	if err != nil {
		return err
	}
	engine, err := metricqueryservice.NewEngine(
		metricqueryservice.EngineDeps{Metrics: metrics},
		metricqueryservice.Options{MaxSessions: d.sessionMetricMaxSessions, MaxRewrittenBytes: d.sessionMetricMaxRewrittenBytes},
	)
	if err != nil {
		return err
	}
	if s.sessions, err = metricqueryservice.NewSessions(engine, store); err != nil {
		return err
	}
	s.agents, err = metricqueryservice.NewAgents(engine, store)
	return err
}

func (s *metricQuerySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessionmetricsrest.Mount(mux, baseURL, s.sessions, v)
	agentmetricsrest.Mount(mux, baseURL, s.agents, v)
}

func (s *metricQuerySlot) connect(r *resolver.Resolver) error {
	if s.sessions == nil || s.agents == nil {
		return errors.New("the metric query services are not built")
	}
	r.UseSessionMetrics(s.sessions)
	r.UseAgentMetrics(s.agents)
	return nil
}
