package recipestore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// revisionRef is a revision and its recipe.
type revisionRef struct {
	revision recipeentity.RevisionID
	recipe   recipeentity.RecipeID
}

// findRevisions reads the revisionRef of each id that exists. An id is that of the revision or
// of a row under it.
type findRevisions[K comparable] func(ctx context.Context, tx pgx.Tx, ids []K) (map[K]revisionRef, error)

// revisionsGet is the partial bulk get of revisions by K. The gate is the READ of the recipe
// of each item; the rows of all the items are read at the first one that passes.
type revisionsGet[K comparable] struct {
	s    *Store
	ids  []K
	find findRevisions[K]
	// refs is the revision of each item that exists, got what was read; got is nil until a read
	// without an error.
	refs map[K]revisionRef
	got  map[recipeentity.RevisionID]recipe.RevisionOf
}

func (*revisionsGet[K]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: recipe.BulkGetOperation(), Kind: rbac.BulkFieldOwners}
}

func (*revisionsGet[K]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *revisionsGet[K]) Items() []K { return r.ids }

func (*revisionsGet[K]) Targets(K) []entity.RuntimeID { return nil }

func (r *revisionsGet[K]) FieldOwners(ctx context.Context, tx pgx.Tx, items []K) ([]entity.RuntimeID, error) {
	refs, err := r.find(ctx, tx, items)
	if err != nil {
		return nil, db.TranslateError(err, recipe.Type(), errcode.Read)
	}
	r.refs = refs
	// The zero id is that of an item that does not exist.
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		if ref, ok := refs[id]; ok {
			out[i] = ref.recipe.Runtime()
		}
	}
	return out, nil
}

func (r *revisionsGet[K]) Read(ctx context.Context, tx pgx.Tx, id K) (recipe.RevisionOf, error) {
	if r.got == nil {
		got, err := r.load(ctx, tx)
		if err != nil {
			return recipe.RevisionOf{}, db.TranslateError(err, recipe.Type(), errcode.Read)
		}
		r.got = got
	}
	ref, ok := r.refs[id]
	v, found := r.got[ref.revision]
	if !ok || !found {
		return recipe.RevisionOf{}, errcode.NewEntity(recipe.Type(), errcode.Read, errcode.NotFound)
	}
	return v, nil
}

func (r *revisionsGet[K]) load(ctx context.Context, tx pgx.Tx) (map[recipeentity.RevisionID]recipe.RevisionOf, error) {
	recipeIDs := make([]recipeentity.RecipeID, 0, len(r.refs))
	ids := make([]uuid.UUID, 0, len(r.refs))
	for _, ref := range r.refs {
		recipeIDs = append(recipeIDs, ref.recipe)
		ids = append(ids, ref.revision.UUID())
	}
	recipes, err := r.s.read(ctx, tx, recipeIDs)
	if err != nil {
		return nil, err
	}
	rows, err := r.s.q.ListRevisions(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	kids, err := r.s.children(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[recipeentity.RevisionID]recipe.RevisionOf, len(rows))
	for _, row := range rows {
		owner := recipes[row.RecipeID]
		revision, err := kids.revision(owner.Kind, recipe.SavedRevision{ID: row.ID, Number: row.Number, CreatedAt: row.CreatedAt.Time}, row.CommonSettings, row.Inputs)
		if err != nil {
			return nil, fmt.Errorf("read the recipe revision %s: %w", row.ID, err)
		}
		out[row.ID] = recipe.RevisionOf{Recipe: owner, Revision: revision}
	}
	return out, nil
}

func (s *Store) revisionsByID(ctx context.Context, tx pgx.Tx, ids []recipeentity.RevisionID) (map[recipeentity.RevisionID]revisionRef, error) {
	rows, err := s.q.RecipeRevisionOwners(ctx, tx, fieldUUIDs(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[recipeentity.RevisionID]revisionRef, len(rows))
	for _, r := range rows {
		out[r.ID] = revisionRef{revision: r.ID, recipe: r.RecipeID}
	}
	return out, nil
}

func (s *Store) revisionsByConfiguration(ctx context.Context, tx pgx.Tx, ids []recipeentity.ConfigurationID) (map[recipeentity.ConfigurationID]revisionRef, error) {
	rows, err := s.q.RecipeConfigurationRevisions(ctx, tx, fieldUUIDs(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[recipeentity.ConfigurationID]revisionRef, len(rows))
	for _, r := range rows {
		out[r.ID] = revisionRef{revision: r.RevisionID, recipe: r.RecipeID}
	}
	return out, nil
}

func (s *Store) revisionsByDeviceSupport(ctx context.Context, tx pgx.Tx, ids []recipeentity.DeviceSupportID) (map[recipeentity.DeviceSupportID]revisionRef, error) {
	rows, err := s.q.RecipeDeviceSupportRevisions(ctx, tx, fieldUUIDs(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[recipeentity.DeviceSupportID]revisionRef, len(rows))
	for _, r := range rows {
		out[r.ID] = revisionRef{revision: r.RevisionID, recipe: r.RecipeID}
	}
	return out, nil
}

func fieldUUIDs[F entity.FieldKind](ids []entity.FieldID[F]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
