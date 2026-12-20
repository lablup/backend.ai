package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	deploymentrevisionpresetsrest "github.com/lablup/backend.ai/internal/api/rest/deploymentrevisionpresets"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentrevisionpresetstore "github.com/lablup/backend.ai/internal/store/api/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// deploymentRevisionPresetSlot is the slot of the DeploymentRevisionPreset (REST tag deploymentrevisionpresets).
type deploymentRevisionPresetSlot struct {
	emptySlot
	store *deploymentrevisionpresetstore.Store
}

func (s *deploymentRevisionPresetSlot) build(d storeDeps) error {
	store, err := deploymentrevisionpresetstore.New(deploymentrevisionpresetstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *deploymentRevisionPresetSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	deploymentrevisionpresetsrest.Mount(mux, baseURL, s.store, v)
}

func (s *deploymentRevisionPresetSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the deployment revision preset store is not built")
	}
	r.UseDeploymentRevisionPresets(s.store)
	return nil
}
