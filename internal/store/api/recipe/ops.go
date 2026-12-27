package recipestore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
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
	"github.com/lablup/backend.ai/internal/store/common/db"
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
	content, err := split(in)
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
	return []rbac.Requirement{rbac.RelationRequirement{Op: recipe.ReferenceReadOperation(), Ends: ends}}
}

func (createWrite) AuditTargets(v recipe.Recipe) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (recipe.Recipe, error) {
	spec := createSpec{s: w.s, in: w.in, content: w.content, creator: w.creator, scope: w.s.gate.PublicID()}
	switch w.in.ScopeType {
	case recipe.ScopeProject:
		spec.scope = w.in.ProjectID.Runtime()
	case recipe.ScopeUser:
		spec.scope = w.in.UserID.Runtime()
	case recipe.ScopePublic:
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

// GetRevision reads a revision, current or not, with its recipe, with the READ of that recipe.
// A revision that does not exist and one of a recipe the caller may not read answer the same.
// A revision of a deleted recipe is returned as well.
func (s *Store) GetRevision(ctx context.Context, id recipeentity.RevisionID) (recipe.RevisionOf, error) {
	return pipeline.Read(ctx, s.std.Pipeline, &revisionRead{s: s, id: id})
}

// revisionRead is the read of GetRevision. recipe is that of the revision.
type revisionRead struct {
	s      *Store
	id     recipeentity.RevisionID
	recipe recipeentity.RecipeID
}

func (*revisionRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: recipe.GetRevisionOperation()}
}

func (*revisionRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *revisionRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := r.s.q.RecipeRevisionOwners(ctx, tx, []uuid.UUID{r.id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, recipe.Type(), errcode.Read)
	}
	if len(owners) == 0 {
		return nil, errcode.NewEntity(recipe.Type(), errcode.Read, errcode.NotFound)
	}
	r.recipe = owners[0].RecipeID
	return []entity.RuntimeID{r.recipe.Runtime()}, nil
}

func (r *revisionRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (recipe.RevisionOf, error) {
	v, err := r.s.readRevision(ctx, tx, r.recipe, r.id)
	if err != nil {
		return recipe.RevisionOf{}, db.TranslateError(err, recipe.Type(), errcode.Read)
	}
	return v, nil
}

func (s *Store) readRevision(ctx context.Context, tx pgx.Tx, owner recipeentity.RecipeID, id recipeentity.RevisionID) (recipe.RevisionOf, error) {
	ids := []uuid.UUID{id.UUID()}
	recipes, err := s.read(ctx, tx, []recipeentity.RecipeID{owner})
	if err != nil {
		return recipe.RevisionOf{}, err
	}
	rows, err := s.q.ListRevisions(ctx, tx, ids)
	if err != nil {
		return recipe.RevisionOf{}, err
	}
	found, ok := recipes[owner]
	if !ok || len(rows) == 0 {
		return recipe.RevisionOf{}, errcode.NewEntity(recipe.Type(), errcode.Read, errcode.NotFound)
	}
	kids, err := s.children(ctx, tx, ids)
	if err != nil {
		return recipe.RevisionOf{}, err
	}
	row := rows[0]
	revision, err := kids.revision(found.Kind, recipe.SavedRevision{ID: row.ID, Number: row.Number, CreatedAt: row.CreatedAt.Time}, row.CommonSettings, row.Inputs)
	if err != nil {
		return recipe.RevisionOf{}, fmt.Errorf("read the recipe revision %s: %w", row.ID, err)
	}
	return recipe.RevisionOf{Recipe: found, Revision: revision}, nil
}
