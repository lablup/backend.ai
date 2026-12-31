package recipestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Start settles what a create from a recipe makes: the revision, the combination and the final
// settings (recipe.Settle). It writes nothing; the create checks the settings and stores them.
// It needs what Suggest needs, and reads the primary, so that a recipe or a revision made just
// before is found.
func (s *Store) Start(ctx context.Context, in recipe.StartInput) (recipe.Started, error) {
	var none recipe.Started
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(recipe.Type(), errcode.Create, errcode.Unauthorized)
	}
	if err := in.Check(); err != nil {
		return none, err
	}
	read := suggestRead{
		s: s, in: in.SuggestInput, recipe: recipe.Recipe{Kind: in.Kind}, user: acting.ID, target: db.ReadPrimary, start: true,
		only: in.ConfigurationID, record: in.Record,
	}
	if o := in.Owner; o != nil && *o != acting.ID {
		read.user, read.owner = *o, o
	}
	v, err := s.Get(ctx, in.RecipeID)
	if err != nil {
		// Recorded as the refusal of a reference of the create is.
		return pipeline.Write(ctx, s.std.Pipeline, failedStart{read: read, err: err})
	}
	if v.Kind != in.Kind {
		return none, errcode.NewEntity(recipe.Type(), in.Operation(), errcode.InvalidInput).
			WithMsg("the recipe is not of the kind of the request")
	}
	device, err := in.Device()
	if err != nil {
		return none, err
	}
	in.DeviceModelID = device
	read.recipe = v
	read.overlay = recipe.MergeInput{
		Request: in.Written, Values: in.Values, RevisionOnly: in.DeploymentID != nil, ListsFrontends: in.ListsFrontends,
	}
	got, err := pipeline.Read(ctx, s.std.Pipeline, read)
	if err != nil {
		// A read records nothing, and the create a start stands for records its refusal.
		return pipeline.Write(ctx, s.std.Pipeline, failedStart{read: read, err: err})
	}
	return recipe.Settle(in, got)
}

// failedStart records a start whose read failed with err, as the create records its own
// refusal: `denied` when the gate refuses the requirement, else the failure of the read. It
// writes nothing else.
type failedStart struct {
	read suggestRead
	err  error
}

func (w failedStart) Requirement() rbac.Requirement { return w.read.Requirement() }

func (w failedStart) References() []rbac.Requirement { return w.read.References() }

func (w failedStart) Write(context.Context, pgx.Tx, pipeline.Granted) (recipe.Started, error) {
	return recipe.Started{}, w.err
}
