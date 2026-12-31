package recipeapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// WithDeploymentRecipes returns the deployment Ops whose Create and AddRevision fill a request
// that names a recipe with the recipe (BEP-1106) before those of ops, which check and store the
// result as that of any other request. The other operations are the ones of ops.
func WithDeploymentRecipes(ops deploymentapi.Ops, recipes Starter) deploymentapi.Ops {
	return deploymentsFromRecipes{Ops: ops, recipes: recipes}
}

type deploymentsFromRecipes struct {
	deploymentapi.Ops
	recipes Starter
}

// Create creates a deployment. A request that names a recipe is filled with the recipe first.
func (f deploymentsFromRecipes) Create(ctx context.Context, in deployment.CreateInput) (deployment.Deployment, error) {
	if in.Recipe == nil {
		return f.Ops.Create(ctx, in)
	}
	start, err := deploymentStart(errcode.Create, in.Revision, in.Recipe, in.RecipeDeviceModelID)
	if err != nil {
		return deployment.Deployment{}, err
	}
	start.ProjectID, start.ListsFrontends = &in.ProjectID, in.Frontends != nil
	if in.ResourceGroupID != (entity.ResourceGroupID{}) {
		start.ResourceGroupID = &in.ResourceGroupID
	}
	values := writtenDeploymentValues(in)
	start.Written.(*recipe.DeploymentSettings).DeploymentValues = values
	started, err := f.recipes.Start(ctx, start)
	if err != nil {
		return deployment.Deployment{}, err
	}
	settings, ok := started.Settings.(*recipe.DeploymentSettings)
	if !ok {
		return deployment.Deployment{}, deploymentapi.InvalidInput(errcode.Create, "the recipe is not of a deployment")
	}
	out := startedCreate(in, settings.DeploymentValues)
	out.ResourceGroupID, out.Started = started.ResourceGroupID, &started.Recipe
	if out.Revision, err = StartedRevision(errcode.Create, in.Revision, started); err != nil {
		return deployment.Deployment{}, err
	}
	return f.Ops.Create(ctx, out)
}

// AddRevision adds a revision. A request that names a recipe is filled with the recipe first:
// the combination is of the resource group of the deployment.
func (f deploymentsFromRecipes) AddRevision(ctx context.Context, in deployment.AddRevisionInput) (deployment.Revision, error) {
	if in.Recipe == nil {
		return f.Ops.AddRevision(ctx, in)
	}
	start, err := deploymentStart(errcode.Update, in.Revision, in.Recipe, in.RecipeDeviceModelID)
	if err != nil {
		return deployment.Revision{}, err
	}
	start.DeploymentID = &in.DeploymentID
	start.Record = &rbac.SingleRequirement{Op: deployment.AddRevisionOperation(), ID: in.DeploymentID.Runtime()}
	started, err := f.recipes.Start(ctx, start)
	if err != nil {
		return deployment.Revision{}, err
	}
	rev, err := StartedRevision(errcode.Update, in.Revision, started)
	if err != nil {
		return deployment.Revision{}, err
	}
	return f.Ops.AddRevision(ctx, deployment.AddRevisionInput{DeploymentID: in.DeploymentID, Revision: rev, Started: &started.Recipe})
}

// deploymentStart is what the revision of a deployment recipe is settled from, without the
// project or the deployment. A request with a recipe of a deployment names no model, so no
// revision preset either.
func deploymentStart(op errcode.Operation, rev deployment.RevisionInput, r *recipeentity.Request, device *devicemodelentity.DeviceModelID) (recipe.StartInput, error) {
	var none recipe.StartInput
	if rev.NamesModel() {
		return none, deploymentapi.InvalidInput(op, "a request with a recipe of a deployment names no revision preset and no model")
	}
	device, err := RequestedDevice(op, device, rev.DeviceModelID)
	if err != nil {
		return none, err
	}
	written := WrittenRevision(rev)
	return recipe.StartInput{
		SuggestInput: recipe.SuggestInput{RecipeID: r.RecipeID, RevisionID: r.RevisionID},
		Kind:         recipe.KindDeployment, ConfigurationID: r.ConfigurationID, DeviceModelID: device,
		Written: &recipe.DeploymentSettings{InitialRevision: &written}, Values: r.Inputs,
	}, nil
}
