package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessionlogsrest "github.com/lablup/backend.ai/internal/api/rest/sessionlogs"
	"github.com/lablup/backend.ai/internal/api/validate"
	logqueryservice "github.com/lablup/backend.ai/internal/service/logquery"
)

// logQuerySlot is the slot of the session log queries.
type logQuerySlot struct {
	emptySlot
	sessions *logqueryservice.Sessions
}

func (s *logQuerySlot) build(storeDeps) error {
	deps := logqueryservice.Deps{
		Authorizer: logqueryservice.Deny{},
	}
	var err error
	s.sessions, err = logqueryservice.NewSessions(deps, logqueryservice.Options{})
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
