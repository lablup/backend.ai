package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	rolepresetsrest "github.com/lablup/backend.ai/internal/api/rest/rolepresets"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rolepresetstore "github.com/lablup/backend.ai/internal/store/api/rolepreset"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// rolePresetSlot is the slot of the RolePreset (REST tag role-presets).
type rolePresetSlot struct {
	emptySlot
	store *rolepresetstore.Store
}

func (s *rolePresetSlot) build(d storeDeps) error {
	st, err := rolepresetstore.New(rolepresetstore.Deps{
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
	s.store = st
	return nil
}

func (s *rolePresetSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	rolepresetsrest.Mount(mux, baseURL, s.store, v)
}

func (s *rolePresetSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the role preset store is not built")
	}
	r.UseRolePresets(s.store)
	return nil
}
