package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	globalsettingsrest "github.com/lablup/backend.ai/internal/api/rest/globalsettings"
	"github.com/lablup/backend.ai/internal/api/validate"
	globalsettingsstore "github.com/lablup/backend.ai/internal/store/api/globalsettings"
)

// globalSettingsSlot is the slot of the global values (REST tag global-settings).
type globalSettingsSlot struct {
	emptySlot
	store *globalsettingsstore.Store
}

func (s *globalSettingsSlot) build(d storeDeps) error {
	store, err := globalsettingsstore.New(globalsettingsstore.Deps{Pipeline: d.env})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *globalSettingsSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	globalsettingsrest.Mount(mux, baseURL, s.store, v)
}

func (s *globalSettingsSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the global settings store is not built")
	}
	r.UseGlobalSettings(s.store)
	return nil
}
