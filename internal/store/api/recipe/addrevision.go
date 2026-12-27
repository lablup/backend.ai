package recipestore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// AddRevision writes the next revision of a recipe, makes it current and returns it. The gate
// is the UPDATE of the recipe and, as for a create, the READ of the images and virtual folders
// named. A deleted recipe is a conflict. It checks the input as a create does.
func (s *Store) AddRevision(ctx context.Context, id recipeentity.RecipeID, in recipe.RevisionInput) (recipe.SavedRevision, error) {
	w := addRevisionWrite{s: s, id: id}
	shape, err := pipeline.Read(ctx, s.std.Pipeline, shapeRead{s: s, id: id})
	if err != nil {
		// The write decides again, so that a refusal is in the audit log.
		w.failed = err
		return pipeline.Write(ctx, s.std.Pipeline, w)
	}
	revision, err := in.Parse(recipe.Kind(shape.Kind), recipe.ScopeType(shape.ScopeType))
	if err != nil {
		return recipe.SavedRevision{}, err
	}
	w.revision = revision
	w.spec = createSpec{s: s, in: recipe.CreateInput{
		Common: revision.Common, Inputs: revision.Inputs,
		Configurations: revision.Configurations, Unsupported: revision.Unsupported,
	}}
	if w.spec.content, err = split(w.spec.in); err != nil {
		return recipe.SavedRevision{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, w)
}

// shapeRead reads what the settings of a new revision are checked against, for a caller that
// may update the recipe.
type shapeRead struct {
	s  *Store
	id recipeentity.RecipeID
}

func (r shapeRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: recipe.AddRevisionOperation(), ID: r.id.Runtime()}
}

func (shapeRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r shapeRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sqlgen.GetRecipeShapeRow, error) {
	shape, err := r.s.q.GetRecipeShape(ctx, tx, r.id)
	if err != nil {
		return shape, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	return shape, nil
}

// addRevisionWrite is the write of AddRevision. failed is the error of the shape read, which
// ends the write after the gate.
type addRevisionWrite struct {
	s        *Store
	id       recipeentity.RecipeID
	revision recipe.Revision
	spec     createSpec
	failed   error
}

func (w addRevisionWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: recipe.AddRevisionOperation(), ID: w.id.Runtime()}
}

// References is one READ decision over the images and virtual folders the revision names.
func (w addRevisionWrite) References() []rbac.Requirement {
	ends := w.spec.content.readEnds()
	if len(ends) == 0 {
		return nil
	}
	return []rbac.Requirement{rbac.RelationRequirement{Op: recipe.ReferenceReadOperation(), Ends: ends}}
}

func (w addRevisionWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (recipe.SavedRevision, error) {
	none := recipe.SavedRevision{}
	if w.failed != nil {
		return none, w.failed
	}
	locked, err := w.s.lockForRevision(ctx, tx, w.id)
	if err != nil {
		return none, err
	}
	latest, err := w.s.q.GetLatestRevision(ctx, tx, w.id)
	if err != nil {
		return none, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	kind := recipe.Kind(locked.Kind)
	previous, err := w.s.savedRevision(ctx, tx, kind, latest.ID)
	if err != nil {
		return none, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	inherited, err := w.revision.Inherited(previous)
	if err != nil {
		return none, fmt.Errorf("compare with the revision before: %w", err)
	}
	if err := w.spec.lockReferred(ctx, tx); err != nil {
		return none, translate(err)
	}
	made, err := w.spec.insertRevision(ctx, tx, w.id, latest.Number+1)
	if err != nil {
		return none, translate(err)
	}
	if err := w.inherit(ctx, tx, made, inherited); err != nil {
		return none, translate(err)
	}
	out, err := w.s.savedRevision(ctx, tx, kind, made.id)
	if err != nil {
		return none, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	return out, nil
}

// inherit writes the statuses the configurations of the new revision keep.
func (w addRevisionWrite) inherit(ctx context.Context, tx pgx.Tx, made writtenRevision, inherited map[string][]recipe.DeviceSupport) error {
	for i, g := range w.revision.Configurations {
		for _, d := range inherited[g.Name] {
			p := sqlgen.InheritDeviceSupportParams{
				RevisionID: made.id, ConfigurationID: &made.configurations[i],
				DeviceModelID: d.DeviceModelID, Status: string(d.Status), VerifiedBy: d.VerifiedBy,
			}
			if d.VerifiedAt != nil {
				p.VerifiedAt.Time, p.VerifiedAt.Valid = *d.VerifiedAt, true
			}
			if err := w.s.q.InheritDeviceSupport(ctx, tx, p); err != nil {
				return err
			}
		}
	}
	return nil
}

// lockForRevision locks the recipe for a write of its revisions; a deleted one is a conflict.
func (s *Store) lockForRevision(ctx context.Context, tx pgx.Tx, id recipeentity.RecipeID) (sqlgen.LockRecipeForRevisionRow, error) {
	locked, err := s.q.LockRecipeForRevision(ctx, tx, id)
	if err != nil {
		return locked, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	if lifecycle.State(locked.State) != lifecycle.StateReady {
		return locked, errcode.NewEntity(recipe.Type(), errcode.Update, errcode.Conflict).WithMsg("the recipe is deleted")
	}
	return locked, nil
}

// savedRevisions reads the revisions of ids of a recipe of kind, with one statement for each
// table.
func (s *Store) savedRevisions(ctx context.Context, conn sqlgen.DBTX, kind recipe.Kind, ids []recipeentity.RevisionID) (map[recipeentity.RevisionID]recipe.SavedRevision, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListRevisions(ctx, conn, raw)
	if err != nil {
		return nil, err
	}
	kids, err := s.children(ctx, conn, raw)
	if err != nil {
		return nil, err
	}
	out := make(map[recipeentity.RevisionID]recipe.SavedRevision, len(rows))
	for _, r := range rows {
		v, err := kids.revision(kind, recipe.SavedRevision{ID: r.ID, Number: r.Number, CreatedAt: r.CreatedAt.Time}, r.CommonSettings, r.Inputs)
		if err != nil {
			return nil, fmt.Errorf("read the recipe revision %s: %w", r.ID, err)
		}
		out[r.ID] = v
	}
	return out, nil
}

// savedRevision is savedRevisions of one revision that exists.
func (s *Store) savedRevision(ctx context.Context, conn sqlgen.DBTX, kind recipe.Kind, id recipeentity.RevisionID) (recipe.SavedRevision, error) {
	got, err := s.savedRevisions(ctx, conn, kind, []recipeentity.RevisionID{id})
	if err != nil {
		return recipe.SavedRevision{}, err
	}
	v, ok := got[id]
	if !ok {
		return recipe.SavedRevision{}, fmt.Errorf("the recipe revision %s is gone", id)
	}
	return v, nil
}
