package recipestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Lock reads the recipe and holds the lock of its row until the end of the transaction. A
// recipe that is not deleted is a conflict of the purge.
func (r recipeRows) Lock(ctx context.Context, tx pgx.Tx, id recipeentity.RecipeID, op errcode.Operation) (recipe.Recipe, error) {
	state, err := r.s.q.LockRecipeForPurge(ctx, tx, id)
	if err != nil {
		return recipe.Recipe{}, db.TranslateError(err, recipe.Type(), op)
	}
	if lifecycle.State(state) != lifecycle.StateDeleted {
		return recipe.Recipe{}, recipe.PurgeNotDeleted()
	}
	return r.Read(ctx, tx, id, op)
}

func (r recipeRows) PurgeRow(id recipeentity.RecipeID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (recipeRows) Updatable(cur recipe.Recipe) error {
	if cur.State != lifecycle.StateReady {
		return lifecycle.New(recipe.Type()).Update()
	}
	return nil
}

func (r recipeRows) UpdateRow(id recipeentity.RecipeID, in recipe.UpdateInput) row.Updater[recipe.Recipe] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r recipeRows) SoftDeleteRow(id recipeentity.RecipeID) row.Updater[recipe.Recipe] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.SoftDelete}
}

func (r recipeRows) RestoreRow(id recipeentity.RecipeID) row.Updater[recipe.Recipe] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Restore}
}

// RequestPurgeRow is not used: a recipe has no desired state and the purge deletes the row at
// once (PurgeRow). It is a conflict.
func (r recipeRows) RequestPurgeRow(id recipeentity.RecipeID) row.PurgeRequester[recipe.Recipe] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Purge}
}

// updateSpec is the row.Updater of the name and the description.
type updateSpec struct {
	s  *Store
	id recipeentity.RecipeID
	in recipe.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[recipe.Recipe], error) {
	p := sqlgen.UpdateRecipeParams{ID: u.id, Name: textOf(u.in.Name), ClearDescription: u.in.Description.IsNull()}
	if v, ok := u.in.Description.Get(); ok {
		p.Description = pgtype.Text{String: v, Valid: true}
	}
	_, found, err := db.Optional(u.s.q.UpdateRecipe(ctx, tx, p))
	switch {
	case db.UniqueViolated(err):
		return row.Updated[recipe.Recipe]{}, recipe.NameTaken(errcode.Update)
	case err != nil:
		return row.Updated[recipe.Recipe]{}, db.TranslateError(err, recipe.Type(), errcode.Update)
	case !found:
		return row.Updated[recipe.Recipe]{}, nil
	}
	v, err := u.s.rows.Read(ctx, tx, u.id, errcode.Update)
	return row.Updated[recipe.Recipe]{Value: v, Change: row.Changed}, err
}

// Guards tells a deleted recipe, which no update changes, from a missing one.
func (u updateSpec) Guards() []row.Guard { return []row.Guard{readyGuard{s: u.s, id: u.id}} }

// readyGuard holds for a ready recipe and for a recipe that does not exist.
type readyGuard struct {
	s  *Store
	id recipeentity.RecipeID
}

func (g readyGuard) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	state, found, err := db.Optional(g.s.q.GetRecipeState(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	return !found || lifecycle.State(state) == lifecycle.StateReady, nil
}

func (readyGuard) Err() error { return lifecycle.New(recipe.Type()).Update() }

// lifetimeSpec is the row.Updater of the soft delete and of the restore. A repeat of the
// request finds the recipe as asked and changes nothing; a restore that finds the project or
// the user not ready is a conflict. With the operation Purge it is the conflict of a purge
// request, which a recipe does not have.
type lifetimeSpec struct {
	s  *Store
	id recipeentity.RecipeID
	op errcode.Operation
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[recipe.Recipe], error) {
	found, err := l.statement(ctx, tx)
	switch {
	case db.UniqueViolated(err):
		return row.Updated[recipe.Recipe]{}, recipe.NameTaken(l.op)
	case err != nil:
		return row.Updated[recipe.Recipe]{}, db.TranslateError(err, recipe.Type(), l.op)
	case !found:
		return l.unchanged(ctx, tx)
	}
	v, err := l.s.rows.Read(ctx, tx, l.id, l.op)
	return row.Updated[recipe.Recipe]{Value: v, Change: row.Changed}, err
}

// statement runs the update of the request; found is false when it changed no row.
func (l lifetimeSpec) statement(ctx context.Context, tx pgx.Tx) (bool, error) {
	if l.op == errcode.SoftDelete {
		_, found, err := db.Optional(l.s.q.SoftDeleteRecipe(ctx, tx, l.id))
		return found, err
	}
	if l.op == errcode.Restore {
		if err := l.lockScope(ctx, tx); err != nil {
			return false, err
		}
		_, found, err := db.Optional(l.s.q.RestoreRecipe(ctx, tx, l.id))
		return found, err
	}
	return false, errcode.NewEntity(recipe.Type(), l.op, errcode.Conflict).WithMsg("a recipe is purged at once, with no request")
}

// lockScope holds the row of the project or the user of the recipe to the end of the
// transaction. The statement after it reads the state of that row as committed.
func (l lifetimeSpec) lockScope(ctx context.Context, tx pgx.Tx) error {
	if _, err := l.s.q.LockRestoreProject(ctx, tx, l.id); err != nil {
		return err
	}
	_, err := l.s.q.LockRestoreUser(ctx, tx, l.id)
	return err
}

// unchanged reads the recipe that the statement did not change: Missing when it does not
// exist, Unchanged when it is as asked, and else the conflict of the request.
func (l lifetimeSpec) unchanged(ctx context.Context, tx pgx.Tx) (row.Updated[recipe.Recipe], error) {
	state, found, err := db.Optional(l.s.q.GetRecipeState(ctx, tx, l.id))
	if err != nil {
		return row.Updated[recipe.Recipe]{}, db.TranslateError(err, recipe.Type(), l.op)
	}
	if !found {
		return row.Updated[recipe.Recipe]{}, nil
	}
	want := lifecycle.StateDeleted
	if l.op == errcode.Restore {
		want = lifecycle.StateReady
	}
	if lifecycle.State(state) != want {
		return row.Updated[recipe.Recipe]{}, errcode.NewEntity(recipe.Type(), l.op, errcode.Conflict).
			WithMsg("the project or the user of the recipe is not ready")
	}
	v, err := l.s.rows.Read(ctx, tx, l.id, l.op)
	return row.Updated[recipe.Recipe]{Value: v, Change: row.Unchanged}, err
}

func (lifetimeSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a deleted recipe: its revisions go with it, and the foreign
// keys of the workloads empty their references.
type purgeSpec struct {
	q  *sqlgen.Queries
	id recipeentity.RecipeID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteRecipe(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, recipe.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
