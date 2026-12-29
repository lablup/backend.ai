package recipestore

import (
	"context"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Suggest computes the combinations a recipe can start with (recipe.Suggest). The caller needs
// the READ of the recipe and the CREATE of its kind in the project, or the UPDATE of the
// deployment. Only the resource groups the caller may read are told.
func (s *Store) Suggest(ctx context.Context, in recipe.SuggestInput) (recipe.SuggestResult, error) {
	var none recipe.SuggestResult
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(recipe.Type(), errcode.Read, errcode.Unauthorized)
	}
	if err := in.Check(); err != nil {
		return none, err
	}
	// The kind of the recipe tells which CREATE the project asks, so it is read first.
	v, err := s.Get(ctx, in.RecipeID)
	if err != nil {
		return none, err
	}
	// The standby: the free quantities of a suggestion may be a little old.
	return pipeline.Read(ctx, s.std.Pipeline, suggestRead{s: s, in: in, recipe: v, user: acting.ID, target: db.ReadStandby})
}

// suggestRead is the read of Suggest.
type suggestRead struct {
	s      *Store
	in     recipe.SuggestInput
	recipe recipe.Recipe
	user   entity.UserID
	// owner is set for a start of a workload of another user: the create in their scope is asked
	// as well, before their profiles and limits are read.
	owner  *entity.UserID
	target db.ReadTarget
	// overlay is what the request of a start writes over the configurations.
	overlay recipe.MergeInput
	// start is true for the read of a start: a configuration the request cannot be merged with
	// is left out with its reason, and only the configuration of only, when set, is merged.
	start bool
	only  *recipeentity.ConfigurationID
	// record is the requirement of a start for the add of a revision, when its caller gives it.
	record *rbac.SingleRequirement
}

func (r suggestRead) Requirement() rbac.Requirement {
	if r.record != nil {
		return *r.record
	}
	if id := r.in.DeploymentID; id != nil {
		op := deployment.UpdateOperation()
		if r.recipe.Kind == recipe.KindModelDeployment {
			op = deployment.UpdateModelOperation()
		}
		return rbac.SingleRequirement{Op: op, ID: id.Runtime()}
	}
	op := session.CreateOperation()
	switch r.recipe.Kind {
	case recipe.KindDeployment:
		op = deployment.CreateOperation()
	case recipe.KindModelDeployment:
		op = deployment.CreateModelOperation()
	case recipe.KindSession:
	}
	scopes := []entity.RuntimeID{r.in.ProjectID.Runtime()}
	if r.owner != nil {
		scopes = append(scopes, r.owner.Runtime())
	}
	return rbac.ScopeRequirement{Op: op, Scopes: scopes}
}

// References is the READ of the recipe, decided in the transaction of the read as well.
func (r suggestRead) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.SingleRequirement{Op: recipe.SuggestOperation(), ID: r.in.RecipeID.Runtime()}}
}

func (r suggestRead) ReadTarget() db.ReadTarget { return r.target }

func (r suggestRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (recipe.SuggestResult, error) {
	var none recipe.SuggestResult
	if r.recipe.DeletedAt != nil {
		return none, errcode.NewEntity(recipe.Type(), errcode.Read, errcode.Conflict).WithMsg("the recipe is deleted")
	}
	revision := r.recipe.Revision
	if id := r.in.RevisionID; id != nil && *id != revision.ID {
		v, err := r.s.readRevision(ctx, tx, r.in.RecipeID, *id)
		if err != nil {
			return none, err
		}
		revision = v
	}
	target, err := r.s.suggestTarget(ctx, tx, r)
	if err != nil {
		return none, err
	}
	target.overlay, target.start, target.chosen = r.overlay, r.start, r.only
	if r.in.DeploymentID != nil {
		target.operation = errcode.Update
	}
	facts, err := r.s.suggestFacts(ctx, tx, target, revision)
	if err != nil {
		return none, db.TranslateError(err, recipe.Type(), errcode.Read)
	}
	request, err := facts.request(ctx, revision)
	if err != nil {
		return none, err
	}
	suggestions, err := recipe.Suggest(request)
	if err != nil {
		return none, err
	}
	return recipe.SuggestResult{
		Revision: revision, Suggestions: suggestions, GPUKernels: facts.gpuKernels, Refused: *facts.refused,
	}, nil
}

// readRevision reads a revision of the recipe by its id.
func (s *Store) readRevision(ctx context.Context, tx pgx.Tx, id recipeentity.RecipeID, revision recipeentity.RevisionID) (recipe.SavedRevision, error) {
	row, err := s.q.GetRecipeRevision(ctx, tx, sqlgen.GetRecipeRevisionParams{ID: id, RevisionID: revision})
	if err != nil {
		return recipe.SavedRevision{}, db.TranslateError(err, recipe.Type(), errcode.Read)
	}
	kids, err := s.children(ctx, tx, []uuid.UUID{revision.UUID()})
	if err != nil {
		return recipe.SavedRevision{}, db.TranslateError(err, recipe.Type(), errcode.Read)
	}
	v, err := kids.recipe(sqlgen.GetRecipesRow(row))
	return v.Revision, err
}

// suggestTarget is where the workload would be made.
type suggestTarget struct {
	// overlay, start and only are those of suggestRead.
	overlay recipe.MergeInput
	start   bool
	chosen  *recipeentity.ConfigurationID
	// operation is that of the errors of a start: the add of a revision updates.
	operation errcode.Operation
	kind      recipe.Kind
	project   entity.ProjectID
	// user is the one whose profiles and limits apply: the caller, or the owner of the
	// deployment.
	user entity.UserID
	// only is the resource group of the deployment, nil for a project.
	only *entity.ResourceGroupID
	// replicas is that of the request or of the deployment, nil for that of the settings.
	replicas *int32
}

func (s *Store) suggestTarget(ctx context.Context, tx pgx.Tx, r suggestRead) (suggestTarget, error) {
	out := suggestTarget{operation: errcode.Create, kind: r.recipe.Kind, user: r.user, replicas: r.in.Replicas}
	if r.in.DeploymentID == nil {
		out.project = *r.in.ProjectID
		return out, nil
	}
	d, err := s.q.GetSuggestionDeployment(ctx, tx, *r.in.DeploymentID)
	if err != nil {
		return out, db.TranslateError(err, deployment.Type(), errcode.Read)
	}
	// As the add of a revision without a recipe refuses it.
	if r.start && d.IsModel && r.recipe.Kind == recipe.KindDeployment {
		return out, deployment.Conflict(errcode.Update, "the deployment belongs to a model deployment: add a model revision with the model deployment API")
	}
	want := recipe.KindDeployment
	if d.IsModel {
		want = recipe.KindModelDeployment
	}
	if r.recipe.Kind != want {
		return out, errcode.NewEntity(recipe.Type(), errcode.Read, errcode.InvalidInput).
			WithMsg("the recipe is not of the kind of the deployment")
	}
	// As the add of a revision refuses it.
	if err := deployment.CheckActivatable(errcode.Update, deployment.DesiredState(d.DesiredState)); err != nil {
		return out, err
	}
	out.project, out.user, out.only = d.ProjectID, d.OwnerID, &d.ResourceGroupID
	if out.replicas == nil {
		n := max(d.DesiredReplicaCount.Int32, 1)
		out.replicas = &n
	}
	return out, nil
}

// projectStateReady is the state of a project a create takes.
const projectStateReady = "ready"

// projectNotReady is the error of the create of the kind in a project that is not ready.
func projectNotReady(kind recipe.Kind) error {
	const msg = "the project is not ready"
	if kind == recipe.KindSession {
		return errcode.NewEntity(session.Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg)
	}
	return errcode.NewEntity(deployment.Type(), errcode.Create, errcode.Conflict).WithMsg(msg)
}
