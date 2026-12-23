package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	deploymentsrest "github.com/lablup/backend.ai/internal/api/rest/deployments"
	modeldeploymentsrest "github.com/lablup/backend.ai/internal/api/rest/modeldeployments"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	modeldefinitionservice "github.com/lablup/backend.ai/internal/service/modeldefinition"
	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// deploymentSlot is the slot of the Deployment (REST tags deployments and model-deployments):
// its store, the REST tags it mounts and the Ops it gives the GraphQL resolver.
type deploymentSlot struct {
	store *deploymentstore.Store
	ops   deploymentOps
}

// deploymentOps is the store of the deployment with the creation of a model deployment, which
// reads the model definition file of the model folder.
type deploymentOps struct {
	*deploymentstore.Store
	creator *modeldefinitionservice.Creator
}

// CreateModel runs the Creator, in place of the write of the store alone.
func (o deploymentOps) CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	return o.creator.CreateModel(ctx, in)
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
	files, err := vfolderservice.NewReader(vfolderservice.ReaderDeps{Proxies: d.storageProxies}, vfolderservice.ReaderOptions{})
	if err != nil {
		return err
	}
	reader, err := modeldefinitionservice.NewReader(files)
	if err != nil {
		return err
	}
	creator, err := modeldefinitionservice.NewCreator(store, reader)
	if err != nil {
		return err
	}
	s.store, s.ops = store, deploymentOps{Store: store, creator: creator}
	return nil
}

func (s *deploymentSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	deploymentsrest.Mount(mux, baseURL, s.ops, v)
	modeldeploymentsrest.Mount(mux, baseURL, s.ops, v)
}

func (s *deploymentSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the deployment store is not built")
	}
	r.UseDeployments(s.ops)
	return nil
}

func (*deploymentSlot) openPaths() []string { return nil }
