package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	deploymentgroupsrest "github.com/lablup/backend.ai/internal/api/rest/deploymentgroups"
	deploymentsrest "github.com/lablup/backend.ai/internal/api/rest/deployments"
	modeldeploymentsrest "github.com/lablup/backend.ai/internal/api/rest/modeldeployments"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	modeldefinitionservice "github.com/lablup/backend.ai/internal/service/modeldefinition"
	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// deploymentSlot is the slot of the Deployment (REST tags deployments, model-deployments and
// deployment-groups):
// its store, the REST tags it mounts and the Ops it gives the GraphQL resolver.
type deploymentSlot struct {
	store *deploymentstore.Store
	ops   deploymentapi.Ops
	// recipes reads the recipes the revisions started from.
	recipes *recipestore.Store
}

// deploymentOps is the store of the deployment with the writes of revisions that read the model
// definition file of the model folder.
type deploymentOps struct {
	*deploymentstore.Store
	writer *modeldefinitionservice.Writer
	groups *modeldefinitionservice.GroupWriter
}

// CreateModel runs the Writer, in place of the write of the store alone.
func (o deploymentOps) CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	return o.writer.CreateModel(ctx, in)
}

// AddModelRevision runs the Writer, as CreateModel does.
func (o deploymentOps) AddModelRevision(ctx context.Context, in deployment.AddModelRevisionInput) (deployment.ModelRevision, error) {
	return o.writer.AddModelRevision(ctx, in)
}

// CreateDeploymentGroup runs the GroupWriter, as CreateModel does.
func (o deploymentOps) CreateDeploymentGroup(ctx context.Context, in deployment.CreateDeploymentGroupInput) (deployment.DeploymentGroup, error) {
	return o.groups.CreateDeploymentGroup(ctx, in)
}

// AddDeploymentGroupComponent runs the GroupWriter, as CreateModel does.
func (o deploymentOps) AddDeploymentGroupComponent(ctx context.Context, in deployment.AddDeploymentGroupComponentInput) (deployment.DeploymentGroup, error) {
	return o.groups.AddDeploymentGroupComponent(ctx, in)
}

func (s *deploymentSlot) build(d storeDeps) error {
	store, err := deploymentstore.New(deploymentstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     d.audit,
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
	writer, err := modeldefinitionservice.NewWriter(store, reader)
	if err != nil {
		return err
	}
	groups, err := modeldefinitionservice.NewGroupWriter(store, reader, modeldefinitionservice.GroupOptions{})
	if err != nil {
		return err
	}
	recipes, err := slotOf[*recipeSlot](d)
	if err != nil {
		return err
	}
	s.store, s.recipes = store, recipes.store
	s.ops = recipeapi.WithModelRecipes(recipeapi.WithDeploymentRecipes(deploymentOps{Store: store, writer: writer, groups: groups}, recipes.store), recipes.store)
	return nil
}

func (s *deploymentSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	deploymentsrest.Mount(mux, baseURL, deploymentsrest.Stores{Deployments: s.ops, Recipes: s.recipes}, v)
	deploymentgroupsrest.Mount(mux, baseURL, s.ops, v)
	modeldeploymentsrest.Mount(mux, baseURL, modeldeploymentsrest.Stores{Deployments: s.ops, Recipes: s.recipes}, v)
}

func (s *deploymentSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the deployment store is not built")
	}
	r.UseDeployments(s.ops)
	return nil
}

func (*deploymentSlot) openPaths() []string { return nil }
