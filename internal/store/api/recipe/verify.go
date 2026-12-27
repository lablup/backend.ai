package recipestore

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// VerifyDevice marks a device of a run configuration of the current revision as verified by
// the acting user and returns the support of the device. A device already verified keeps its
// user and time.
// It needs the UPDATE of the recipe. A deleted recipe and a configuration of another revision
// are a conflict.
func (s *Store) VerifyDevice(ctx context.Context, in recipe.DeviceMarkInput) (recipe.DeviceSupport, error) {
	return pipeline.Write(ctx, s.std.Pipeline, markWrite{s: s, in: in, verified: true})
}

// UnverifyDevice removes the mark of VerifyDevice, with its permission and failures. A device
// that is not verified stays as it is; one of a generic configuration that was never marked
// gets an unverified support.
func (s *Store) UnverifyDevice(ctx context.Context, in recipe.DeviceMarkInput) (recipe.DeviceSupport, error) {
	return pipeline.Write(ctx, s.std.Pipeline, markWrite{s: s, in: in})
}

// markWrite is the write of VerifyDevice and UnverifyDevice.
type markWrite struct {
	s        *Store
	in       recipe.DeviceMarkInput
	verified bool
}

func (w markWrite) Requirement() rbac.Requirement {
	op := recipe.UnverifyDeviceOperation()
	if w.verified {
		op = recipe.VerifyDeviceOperation()
	}
	return rbac.SingleRequirement{Op: op, ID: w.in.RecipeID.Runtime()}
}

func (w markWrite) AuditTargets(recipe.DeviceSupport) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.RecipeID.Runtime()}
}

func (w markWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (recipe.DeviceSupport, error) {
	fail := func(kind errcode.Kind, msg string) error {
		return errcode.NewEntity(recipe.Type(), errcode.Update, kind).WithMsg(msg)
	}
	translated := func(err error) error { return db.TranslateError(err, recipe.Type(), errcode.Update) }
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return recipe.DeviceSupport{}, errcode.NewEntity(recipe.Type(), errcode.Update, errcode.Unauthorized)
	}
	q := w.s.q
	// The user of the mark before the recipe: a purge of a user locks the user and then writes
	// its recipes.
	if _, err := q.LockRecipeCreator(ctx, tx, acting.ID); err != nil {
		return recipe.DeviceSupport{}, translated(err)
	}
	if _, found, err := db.Optional(q.LockRecipe(ctx, tx, w.in.RecipeID)); err != nil {
		return recipe.DeviceSupport{}, translated(err)
	} else if !found {
		return recipe.DeviceSupport{}, errcode.NewEntity(recipe.Type(), errcode.Update, errcode.NotFound)
	}
	// The device model before the revision: a merge of device models rewrites the supports and
	// holds the model, not the recipe, so what is read below is what the merge left.
	var memory int64
	exists := true
	if model := w.in.DeviceModelID; model != nil {
		var err error
		if memory, exists, err = db.Optional(q.LockRecipeDeviceMemory(ctx, tx, *model)); err != nil {
			return recipe.DeviceSupport{}, translated(err)
		}
	}
	current, err := w.s.rows.Read(ctx, tx, w.in.RecipeID, errcode.Update)
	if err != nil {
		return recipe.DeviceSupport{}, err
	}
	if current.State != lifecycle.StateReady {
		return recipe.DeviceSupport{}, fail(errcode.Conflict, "the recipe is deleted")
	}
	revision := current.Revision
	i := slices.IndexFunc(revision.Configurations, func(c recipe.SavedConfiguration) bool { return c.ID == w.in.ConfigurationID })
	if i < 0 {
		_, found, err := db.Optional(q.GetConfigurationOfRecipe(ctx, tx, sqlgen.GetConfigurationOfRecipeParams{
			ID: w.in.ConfigurationID, RecipeID: w.in.RecipeID,
		}))
		switch {
		case err != nil:
			return recipe.DeviceSupport{}, translated(err)
		case found:
			return recipe.DeviceSupport{}, fail(errcode.Conflict, "the configuration is not of the current revision")
		}
		return recipe.DeviceSupport{}, fail(errcode.NotFound, "the recipe has no such configuration")
	}
	if !exists {
		return recipe.DeviceSupport{}, fail(errcode.InvalidInput, "the device model does not exist")
	}
	c := revision.Configurations[i]
	at := slices.IndexFunc(revision.Supports, w.named(c.ID))
	changed, err := w.mark(ctx, tx, markTarget{revision: revision, configuration: c, at: at, memory: memory, user: acting.ID})
	if err != nil {
		return recipe.DeviceSupport{}, err
	}
	if !changed {
		return revision.Supports[at], nil
	}
	if err := q.TouchRecipe(ctx, tx, w.in.RecipeID); err != nil {
		return recipe.DeviceSupport{}, translated(err)
	}
	after, err := w.s.rows.Read(ctx, tx, w.in.RecipeID, errcode.Update)
	if err != nil {
		return recipe.DeviceSupport{}, err
	}
	return after.Revision.Supports[slices.IndexFunc(after.Revision.Supports, w.named(c.ID))], nil
}

// named reports whether a support is that of the device of the input in the configuration.
func (w markWrite) named(configuration recipeentity.ConfigurationID) func(recipe.DeviceSupport) bool {
	model := w.in.DeviceModelID
	return func(s recipe.DeviceSupport) bool {
		if s.ConfigurationID == nil || *s.ConfigurationID != configuration {
			return false
		}
		if s.DeviceModelID == nil || model == nil {
			return s.DeviceModelID == nil && model == nil
		}
		return *s.DeviceModelID == *model
	}
}

// markTarget is what mark writes on, as read in the transaction.
type markTarget struct {
	revision      recipe.SavedRevision
	configuration recipe.SavedConfiguration
	// at is the index of the support of the device in the supports of the revision, or -1.
	at int
	// memory is that of one device of the model in bytes.
	memory int64
	user   entity.UserID
}

// mark writes the support of the device and reports whether a row changed.
func (w markWrite) mark(ctx context.Context, tx pgx.Tx, t markTarget) (bool, error) {
	q, model := w.s.q, w.in.DeviceModelID
	revision, c, at, user := t.revision, t.configuration, t.at, t.user
	// A support a generic configuration already has is checked again before a mark: another
	// configuration may name the device by now. Removing a mark is never refused for that.
	if at < 0 || (w.verified && c.Condition.Type == recipe.ConditionGeneric) {
		if err := revision.CheckDevice(c, model, t.memory); err != nil {
			return false, err
		}
	}
	var err error
	switch {
	case at < 0:
		if w.verified {
			err = q.CreateVerifiedDeviceSupport(ctx, tx, sqlgen.CreateVerifiedDeviceSupportParams{
				RevisionID: revision.ID, ConfigurationID: &c.ID, DeviceModelID: model, VerifiedBy: &user,
			})
		} else {
			err = q.CreateDeviceSupport(ctx, tx, sqlgen.CreateDeviceSupportParams{
				RevisionID: revision.ID, ConfigurationID: &c.ID, DeviceModelID: model,
			})
		}
	case (revision.Supports[at].Status == recipe.StatusVerified) == w.verified:
		return false, nil
	case w.verified:
		err = q.VerifyDeviceSupport(ctx, tx, sqlgen.VerifyDeviceSupportParams{ID: revision.Supports[at].ID, VerifiedBy: &user})
	default:
		err = q.UnverifyDeviceSupport(ctx, tx, revision.Supports[at].ID)
	}
	if err != nil {
		return false, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	return true, nil
}
