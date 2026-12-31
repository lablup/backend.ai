package recipeapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// WithModelRecipes returns the deployment Ops whose CreateModel and AddModelRevision fill a
// request that names a recipe with the recipe (BEP-1106) before the write of ops, which checks
// and stores the result as that of any other request. The other operations are the ones of ops.
func WithModelRecipes(ops deploymentapi.Ops, recipes Starter) deploymentapi.Ops {
	return modelFromRecipes{Ops: ops, recipes: recipes}
}

type modelFromRecipes struct {
	deploymentapi.Ops
	recipes Starter
}

// CreateModel creates a model deployment. A request that names a recipe is filled with the
// recipe first.
func (f modelFromRecipes) CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	if in.Recipe == nil {
		return f.Ops.CreateModel(ctx, in)
	}
	var none deployment.ModelDeployment
	start, err := modelStart(errcode.Create, in)
	if err != nil {
		return none, err
	}
	started, err := f.recipes.Start(ctx, start)
	if err != nil {
		return none, err
	}
	s, ok := started.Settings.(*recipe.ModelDeploymentSettings)
	if !ok {
		return none, deploymentapi.InvalidInput(errcode.Create, "the recipe is not of a model deployment")
	}
	create := startedCreate(in, s.DeploymentValues)
	create.ResourceGroupID, create.Started = started.ResourceGroupID, &started.Recipe
	if create.Revision, err = StartedRevision(errcode.Create, in.Revision, started); err != nil {
		return none, err
	}
	return f.Ops.CreateModel(ctx, create)
}

// AddModelRevision adds a model revision. A request that names a recipe is filled with the
// recipe first, in the resource group of the deployment.
func (f modelFromRecipes) AddModelRevision(ctx context.Context, in deployment.AddModelRevisionInput) (deployment.ModelRevision, error) {
	if in.Recipe == nil {
		return f.Ops.AddModelRevision(ctx, in)
	}
	var none deployment.ModelRevision
	start, err := modelRevisionStart(in)
	if err != nil {
		return none, err
	}
	started, err := f.recipes.Start(ctx, start)
	if err != nil {
		return none, err
	}
	revision, err := StartedRevision(errcode.Update, in.Revision, started)
	if err != nil {
		return none, err
	}
	return f.Ops.AddModelRevision(ctx, deployment.AddModelRevisionInput{
		ModelDeploymentID: in.ModelDeploymentID, Revision: revision, Started: &started.Recipe,
	})
}

// modelStart is what the recipe of a model deployment create is settled from.
func modelStart(op errcode.Operation, in deployment.CreateInput) (recipe.StartInput, error) {
	out, err := startOfRevision(op, in.Recipe, in.Revision)
	if err != nil {
		return out, err
	}
	out.DeviceModelID, err = RequestedDevice(op, in.RecipeDeviceModelID, in.Revision.DeviceModelID)
	if err != nil {
		return out, err
	}
	out.ProjectID, out.ListsFrontends = &in.ProjectID, in.Frontends != nil
	if in.ResourceGroupID != (entity.ResourceGroupID{}) {
		out.ResourceGroupID = &in.ResourceGroupID
	}
	revision := WrittenModelRevision(in.Revision)
	out.Written = &recipe.ModelDeploymentSettings{DeploymentValues: writtenDeploymentValues(in), InitialRevision: &revision}
	return out, nil
}

// modelRevisionStart is what the recipe of a new model revision is settled from. The id of the
// deployment a model deployment owns is that of the model deployment.
func modelRevisionStart(in deployment.AddModelRevisionInput) (recipe.StartInput, error) {
	out, err := startOfRevision(errcode.Update, in.Recipe, in.Revision)
	if err != nil {
		return out, err
	}
	out.DeviceModelID, err = RequestedDevice(errcode.Update, in.RecipeDeviceModelID, in.Revision.DeviceModelID)
	if err != nil {
		return out, err
	}
	out.DeploymentID = new(entity.NewID[entity.DeploymentKind](in.ModelDeploymentID.UUID()))
	// A refusal is the one of an add without a recipe.
	out.Record = &rbac.SingleRequirement{Op: deployment.AddModelRevisionOperation(), ID: out.DeploymentID.Runtime()}
	revision := WrittenModelRevision(in.Revision)
	out.Written = &recipe.ModelDeploymentSettings{InitialRevision: &revision}
	return out, nil
}

// startOfRevision is the recipe of a request with a revision, which names no revision preset.
func startOfRevision(op errcode.Operation, r *recipeentity.Request, revision deployment.RevisionInput) (recipe.StartInput, error) {
	if revision.PresetID != nil {
		return recipe.StartInput{}, deploymentapi.InvalidInput(op, "a request names a recipe or a revision preset, not both")
	}
	return recipe.StartInput{
		SuggestInput: recipe.SuggestInput{RecipeID: r.RecipeID, RevisionID: r.RevisionID},
		Kind:         recipe.KindModelDeployment, ConfigurationID: r.ConfigurationID, Values: r.Inputs,
	}, nil
}
