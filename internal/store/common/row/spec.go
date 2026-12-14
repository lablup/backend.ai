package row

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// Precondition refuses a create: Violated reports true when the create must not run, and
// Err is the error to return.
type Precondition interface {
	Violated(ctx context.Context, tx pgx.Tx) (bool, error)
	Err() error
}

// Guard refuses an update or a purge that touched no row. Passes reports whether the
// guard holds for the row, and holds when the row does not exist. Err is the error to
// return.
type Guard interface {
	Passes(ctx context.Context, tx pgx.Tx) (bool, error)
	Err() error
}

// Conflict refuses a purge: Exists reports true when something still depends on the
// row, and Err is the error to return.
type Conflict interface {
	Exists(ctx context.Context, tx pgx.Tx) (bool, error)
	Err() error
}

// Change is what an update did to its row.
type Change int

const (
	// Missing: no row has the id.
	Missing Change = iota
	// Unchanged: the row already holds the asked value, and nothing was written.
	Unchanged
	// Changed: the statement changed the row.
	Changed
)

// Updated is the result of an update: the row after it and what the update did. Value is
// the zero value when Change is Missing.
type Updated[T any] struct {
	Value  T
	Change Change
}

// Pair is the two ends of a relation row.
type Pair struct {
	Scope  entity.RuntimeID
	Target entity.RuntimeID
}

// EntityCreator declares the insert of an entity that is a node of the permission graph.
type EntityCreator[T any] interface {
	// Insert writes the row and returns the data read back from it.
	Insert(ctx context.Context, tx pgx.Tx) (T, error)
	// Target is the graph key of the inserted row.
	Target(v T) entity.RuntimeID
	// CreatedIn lists the scopes that own and govern the row.
	CreatedIn(v T) []entity.RuntimeID
	Preconditions() []Precondition
}

// EntityWithRolesCreator is an EntityCreator whose entity type calls for preset roles.
type EntityWithRolesCreator[T any] interface {
	EntityCreator[T]
	// Template holds the values the preset role name templates can name.
	Template(v T) graph.RoleTemplate
}

// Recorder is an optional method of an EntityCreator and an EntityWithRolesCreator. Create
// and CreateWithRoles call Record after the node, the preset roles and the scopes are
// written, with the value Insert returned. It writes what follows the permission graph, the
// history record of the first state.
type Recorder[T any] interface {
	Record(ctx context.Context, tx pgx.Tx, v T) error
}

// FieldCreator declares the insert of a field row of an owner entity. It has no graph row.
type FieldCreator[T any] interface {
	InsertField(ctx context.Context, tx pgx.Tx, owner entity.RuntimeID) (T, error)
	Preconditions() []Precondition
}

// DanglingFieldCreator declares the insert of a field row that has no owner. It has no
// graph row.
type DanglingFieldCreator[T any] interface {
	InsertDangling(ctx context.Context, tx pgx.Tx) (T, error)
	Preconditions() []Precondition
}

// RelationCreator declares the insert of a relation row between a scope and a target.
type RelationCreator interface {
	// InsertRelation writes the row with ON CONFLICT DO NOTHING and reports whether it
	// wrote one.
	InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error)
	Pair() Pair
	Preconditions() []Precondition
}

// Updater declares the update of one row. Update returns Missing when no row matched its
// statement. The guards ride on the statement and are evaluated again for Missing.
type Updater[T any] interface {
	Update(ctx context.Context, tx pgx.Tx) (Updated[T], error)
	Guards() []Guard
}

// PurgeRequester declares the update that asks for a purge (it writes desired_state). The
// worker deletes the row later.
type PurgeRequester[T any] interface {
	Updater[T]
}

// Purger declares the delete of an entity row. Purge reports whether a row was deleted and
// carries the guards on its statement.
type Purger interface {
	Purge(ctx context.Context, tx pgx.Tx) (bool, error)
	Target() entity.RuntimeID
	Guards() []Guard
	Conflicts() []Conflict
}

// RelationPurger declares the delete of a relation row. PurgeRelation reports whether a row
// was deleted.
type RelationPurger interface {
	PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error)
	Pair() Pair
	Conflicts() []Conflict
}
