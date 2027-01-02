package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessionlogsrest "github.com/lablup/backend.ai/internal/api/rest/sessionlogs"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/datasourceplugin"
	logqueryservice "github.com/lablup/backend.ai/internal/service/logquery"
	logquerystore "github.com/lablup/backend.ai/internal/store/api/logquery"
)

// logQuerySlot is the slot of the session log queries.
type logQuerySlot struct {
	emptySlot
	sessions *logqueryservice.Sessions
}

func (s *logQuerySlot) build(d storeDeps) error {
	sources, err := slotOf[*dataSourceSlot](d)
	if err != nil {
		return err
	}
	store, err := logquerystore.New(logquerystore.Deps{Pipeline: d.env, Sources: sources.store})
	if err != nil {
		return err
	}
	registry, err := dataSourceRegistry()
	if err != nil {
		return err
	}
	logs, err := datasourceplugin.NewLogs(registry)
	if err != nil {
		return err
	}
	deps := logqueryservice.Deps{
		Authorizer: store,
		Replicas:   store,
		Logs:       logs,
	}
	s.sessions, err = logqueryservice.NewSessions(deps, logqueryservice.Options{IngestDelay: d.logIngestDelay})
	return err
}

func (s *logQuerySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessionlogsrest.Mount(mux, baseURL, s.sessions, v)
}

func (s *logQuerySlot) connect(r *resolver.Resolver) error {
	if s.sessions == nil {
		return errors.New("the log query service is not built")
	}
	r.UseSessionLogs(s.sessions)
	return nil
}
