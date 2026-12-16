package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessionprofilesrest "github.com/lablup/backend.ai/internal/api/rest/sessionprofiles"
	"github.com/lablup/backend.ai/internal/api/sessionprofileapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sessionprofilestore "github.com/lablup/backend.ai/internal/store/api/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// sessionProfileSlot is the slot of the SessionProfile (REST tag session-profiles).
type sessionProfileSlot struct {
	emptySlot
	store *sessionprofilestore.Store
}

func (s *sessionProfileSlot) build(d storeDeps) error {
	store, err := sessionprofilestore.New(sessionprofilestore.Deps{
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

func (s *sessionProfileSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessionprofilesrest.Mount(mux, baseURL, sessionprofileapi.Stores{SessionProfiles: s.store}, v)
}

func (s *sessionProfileSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the session profile store is not built")
	}
	r.UseSessionProfiles(s.store)
	return nil
}
