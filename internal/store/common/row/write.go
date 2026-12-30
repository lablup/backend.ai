package row

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// Create inserts an entity: preconditions, the insert, the node, the scopes that own and
// govern it, then the Record of the spec when it has one.
func Create[T any](ctx context.Context, g *graph.Writer, tx pgx.Tx, spec EntityCreator[T]) (T, error) {
	var zero T
	if err := checkPreconditions(ctx, tx, spec.Preconditions()); err != nil {
		return zero, err
	}
	v, err := spec.Insert(ctx, tx)
	if err != nil {
		return zero, err
	}
	if err := g.ProvisionIn(ctx, tx, spec.Target(v), spec.CreatedIn(v)); err != nil {
		return zero, err
	}
	if err := record(ctx, tx, spec, v); err != nil {
		return zero, err
	}
	return v, nil
}

// CreateWithRoles inserts an entity and the roles its presets call for: the insert, the
// node, the preset roles, the scopes that own and govern it, then the Record of the spec
// when it has one.
func CreateWithRoles[T any](ctx context.Context, g *graph.Writer, tx pgx.Tx, spec EntityWithRolesCreator[T]) (T, error) {
	var zero T
	v, err := spec.Insert(ctx, tx)
	if err != nil {
		return zero, err
	}
	id := spec.Target(v)
	if err := g.ProvisionGlobal(ctx, tx, id); err != nil {
		return zero, err
	}
	if err := g.ProvisionPresetRoles(ctx, tx, id, spec.Template(v)); err != nil {
		return zero, err
	}
	if err := g.CreatedIn(ctx, tx, id, spec.CreatedIn(v)); err != nil {
		return zero, err
	}
	if err := record(ctx, tx, spec, v); err != nil {
		return zero, err
	}
	return v, nil
}

func record[T any](ctx context.Context, tx pgx.Tx, spec EntityCreator[T], v T) error {
	if r, ok := spec.(Recorder[T]); ok {
		return r.Record(ctx, tx, v)
	}
	return nil
}

// CreateField inserts a field row of the owner after its preconditions.
func CreateField[T any](ctx context.Context, tx pgx.Tx, owner entity.RuntimeID, spec FieldCreator[T]) (T, error) {
	var zero T
	if err := checkPreconditions(ctx, tx, spec.Preconditions()); err != nil {
		return zero, err
	}
	return spec.InsertField(ctx, tx, owner)
}

// CreateDangling inserts a field row that has no owner after its preconditions.
func CreateDangling[T any](ctx context.Context, tx pgx.Tx, spec DanglingFieldCreator[T]) (T, error) {
	var zero T
	if err := checkPreconditions(ctx, tx, spec.Preconditions()); err != nil {
		return zero, err
	}
	return spec.InsertDangling(ctx, tx)
}

// Update runs the update. When the spec returns Missing it evaluates the guards one by one
// and returns the error of the first that fails. When all pass the row does not exist and
// the result is Missing with no error.
func Update[T any](ctx context.Context, tx pgx.Tx, spec Updater[T]) (Updated[T], error) {
	u, err := spec.Update(ctx, tx)
	if err != nil {
		return Updated[T]{}, err
	}
	if u.Change != Missing {
		return u, nil
	}
	return Updated[T]{}, firstFailedGuard(ctx, tx, spec.Guards())
}

// RequestPurge writes the update that asks for a purge. It is Update for a spec that writes
// desired_state; the history record is the caller's.
func RequestPurge[T any](ctx context.Context, tx pgx.Tx, spec PurgeRequester[T]) (Updated[T], error) {
	return Update(ctx, tx, Updater[T](spec))
}

// Purge deletes an entity row: conflicts, the delete, the teardown of its graph rows. When
// no row was deleted it evaluates the guards as Update does, and the result is false with
// no error when all pass.
func Purge(ctx context.Context, g *graph.Writer, tx pgx.Tx, spec Purger) (bool, error) {
	if err := checkConflicts(ctx, tx, spec.Conflicts()); err != nil {
		return false, err
	}
	ok, err := spec.Purge(ctx, tx)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, firstFailedGuard(ctx, tx, spec.Guards())
	}
	if err := g.Teardown(ctx, tx, spec.Target()); err != nil {
		return false, err
	}
	return true, nil
}

// CreateRelation inserts a relation row: preconditions, the insert, the scope governing
// the target under READ, and READ on the scope added to what the target holds of it. The
// graph rows are written whether or not the row was new.
func CreateRelation(ctx context.Context, g *graph.Writer, tx pgx.Tx, spec RelationCreator) (bool, error) {
	if err := checkPreconditions(ctx, tx, spec.Preconditions()); err != nil {
		return false, err
	}
	inserted, err := spec.InsertRelation(ctx, tx)
	if err != nil {
		return false, err
	}
	p := spec.Pair()
	if err := g.Govern(ctx, tx, graph.Link{Scope: p.Scope, Entity: p.Target}, rbac.PermissionRead); err != nil {
		return false, err
	}
	if err := g.WidenShare(ctx, tx, graph.Link{Scope: p.Target, Entity: p.Scope}, rbac.PermissionRead); err != nil {
		return false, err
	}
	return inserted, nil
}

// LinkCreated is CreateRelation for an entity the same transaction creates. It leaves the change
// mark of ctx as it is: no user holds a permission through the entity yet, and the creation of
// an entity does not move the permission position (BEP-1094).
func LinkCreated(ctx context.Context, g *graph.Writer, tx pgx.Tx, spec RelationCreator) (bool, error) {
	apart, _ := graph.WithChangeMark(ctx)
	return CreateRelation(apart, g, tx, spec)
}

// PurgeRelation deletes a relation row: conflicts, the delete, the scope no longer
// governing the target, READ on the scope taken back from the target, and the share
// removed when it holds nothing. Nothing is written when no row was deleted.
func PurgeRelation(ctx context.Context, g *graph.Writer, tx pgx.Tx, spec RelationPurger) (bool, error) {
	if err := checkConflicts(ctx, tx, spec.Conflicts()); err != nil {
		return false, err
	}
	ok, err := spec.PurgeRelation(ctx, tx)
	if err != nil || !ok {
		return false, err
	}
	p := spec.Pair()
	if err := g.Ungovern(ctx, tx, graph.Link{Scope: p.Scope, Entity: p.Target}); err != nil {
		return false, err
	}
	if err := g.NarrowShare(ctx, tx, graph.Link{Scope: p.Target, Entity: p.Scope}, rbac.PermissionRead); err != nil {
		return false, err
	}
	if err := g.UnshareIfEmpty(ctx, tx, graph.Link{Scope: p.Target, Entity: p.Scope}); err != nil {
		return false, err
	}
	return true, nil
}

func checkPreconditions(ctx context.Context, tx pgx.Tx, checks []Precondition) error {
	for _, c := range checks {
		violated, err := c.Violated(ctx, tx)
		if err != nil {
			return err
		}
		if violated {
			return c.Err()
		}
	}
	return nil
}

func checkConflicts(ctx context.Context, tx pgx.Tx, checks []Conflict) error {
	for _, c := range checks {
		exists, err := c.Exists(ctx, tx)
		if err != nil {
			return err
		}
		if exists {
			return c.Err()
		}
	}
	return nil
}

func firstFailedGuard(ctx context.Context, tx pgx.Tx, guards []Guard) error {
	for _, gd := range guards {
		passes, err := gd.Passes(ctx, tx)
		if err != nil {
			return err
		}
		if !passes {
			return gd.Err()
		}
	}
	return nil
}
