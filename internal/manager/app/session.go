package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessionsrest "github.com/lablup/backend.ai/internal/api/rest/sessions"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// sessionSlot is the slot of the Session (REST tag sessions): the session store, and the
// session Ops of the GraphQL resolver.
type sessionSlot struct {
	emptySlot
	store *sessionstore.Store
}

func (s *sessionSlot) build(d storeDeps) error {
	store, err := sessionstore.New(sessionstore.Deps{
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

func (s *sessionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessionsrest.Mount(mux, baseURL, s.store, v)
}

func (s *sessionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the session store is not built")
	}
	r.UseSessions(s.store)
	return nil
}
