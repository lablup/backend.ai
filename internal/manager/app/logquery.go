package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/validate"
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
	deps := logqueryservice.Deps{
		Authorizer: store,
	}
	s.sessions, err = logqueryservice.NewSessions(deps, logqueryservice.Options{})
	return err
}

// mount registers nothing: the session log queries have no REST schema yet.
func (s *logQuerySlot) mount(*http.ServeMux, string, *validate.Validator) {}

func (s *logQuerySlot) connect(r *resolver.Resolver) error {
	if s.sessions == nil {
		return errors.New("the log query service is not built")
	}
	r.UseSessionLogs(s.sessions)
	return nil
}
