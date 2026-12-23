package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	deploymentsrest "github.com/lablup/backend.ai/internal/api/rest/deployments"
	modeldeploymentsrest "github.com/lablup/backend.ai/internal/api/rest/modeldeployments"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// deploymentSlot is the slot of the Deployment (REST tags deployments and model-deployments):
// its store, the REST tags it mounts and the Ops it gives the GraphQL resolver.
type deploymentSlot struct {
	store *deploymentstore.Store
}

func (s *deploymentSlot) build(d storeDeps) error {
	store, err := deploymentstore.New(deploymentstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
		Graph:     graph.New(),
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *deploymentSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	deploymentsrest.Mount(mux, baseURL, s.store, v)
	modeldeploymentsrest.Mount(mux, baseURL, s.store, v)
}

func (s *deploymentSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the deployment store is not built")
	}
	r.UseDeployments(s.store)
	return nil
}

func (*deploymentSlot) openPaths() []string { return nil }
