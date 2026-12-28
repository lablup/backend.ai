package recipestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a recipe with its first revision. A user recipe whose input names no user is
// that of the acting user. It checks the input and writes its values in one form, in place.
func (s *Store) Create(ctx context.Context, in recipe.CreateInput) (recipe.Recipe, error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return recipe.Recipe{}, errcode.NewEntity(recipe.Type(), errcode.Create, errcode.Unauthorized)
	}
	if in.ScopeType == recipe.ScopeUser && in.UserID == nil {
		in.UserID = &acting.ID
	}
	if err := in.Check(); err != nil {
		return recipe.Recipe{}, err
	}
	content, err := split(errcode.Create, in)
	if err != nil {
		return recipe.Recipe{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in, content: content, creator: acting.ID})
}

// createWrite is the write of Create. The audit entry names the recipe it made.
type createWrite struct {
	s       *Store
	in      recipe.CreateInput
	content content
	creator entity.UserID
}

func (w createWrite) Requirement() rbac.Requirement {
	switch w.in.ScopeType {
	case recipe.ScopePublic:
		return rbac.GlobalRequirement{Op: recipe.PublicCreateOperation()}
	case recipe.ScopeProject:
		return rbac.ScopeRequirement{Op: recipe.CreateOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}}
	case recipe.ScopeUser:
	}
	return rbac.ScopeRequirement{Op: recipe.CreateOperation(), Scopes: []entity.RuntimeID{w.in.UserID.Runtime()}}
}

// References is one READ decision over the images and virtual folders the revision names.
func (w createWrite) References() []rbac.Requirement {
	ends := w.content.readEnds()
	if len(ends) == 0 {
		return nil
	}
	return []rbac.Requirement{rbac.RelationRequirement{Op: recipe.ReferenceReadOperation(errcode.Create), Ends: ends}}
}

func (createWrite) AuditTargets(v recipe.Recipe) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (recipe.Recipe, error) {
	spec := createSpec{s: w.s, op: errcode.Create, in: w.in, content: w.content, creator: w.creator, scope: w.s.gate.PublicID()}
	switch w.in.ScopeType {
	case recipe.ScopeProject:
		spec.scope = w.in.ProjectID.Runtime()
	case recipe.ScopeUser:
		spec.scope = w.in.UserID.Runtime()
	case recipe.ScopePublic:
	}
	if err := w.s.checkRequiredSlots(ctx, tx, errcode.Create, w.in); err != nil {
		return recipe.Recipe{}, err
	}
	return row.Create(ctx, w.s.graph, tx, spec)
}

// Get returns a recipe with its current revision, read from the primary. A deleted recipe is
// returned as well.
func (s *Store) Get(ctx context.Context, id recipeentity.RecipeID) (recipe.Recipe, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each recipe of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []recipeentity.RecipeID) (query.Partial[recipeentity.RecipeID, recipe.Recipe], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// BulkGetRevisions reads each revision of ids, current or not, with its recipe, with the READ
// of that recipe. A revision the acting user cannot read or that does not exist is in Failed. A
// deleted recipe is returned as well. It reads any number of revisions with the same number of
// statements.
func (s *Store) BulkGetRevisions(ctx context.Context, ids []recipeentity.RevisionID) (query.Partial[recipeentity.RevisionID, recipe.RevisionOf], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &revisionsGet[recipeentity.RevisionID]{s: s, ids: ids, find: s.revisionsByID})
}

// BulkGetRevisionsByConfiguration is BulkGetRevisions of the revision of each run
// configuration of ids.
func (s *Store) BulkGetRevisionsByConfiguration(ctx context.Context, ids []recipeentity.ConfigurationID) (query.Partial[recipeentity.ConfigurationID, recipe.RevisionOf], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &revisionsGet[recipeentity.ConfigurationID]{s: s, ids: ids, find: s.revisionsByConfiguration})
}

// BulkGetRevisionsByDeviceSupport is BulkGetRevisions of the revision of each device support
// of ids.
func (s *Store) BulkGetRevisionsByDeviceSupport(ctx context.Context, ids []recipeentity.DeviceSupportID) (query.Partial[recipeentity.DeviceSupportID, recipe.RevisionOf], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &revisionsGet[recipeentity.DeviceSupportID]{s: s, ids: ids, find: s.revisionsByDeviceSupport})
}
