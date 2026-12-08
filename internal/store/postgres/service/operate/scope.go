package operate

import (
	"bytes"
	"cmp"
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
)

// ScopeCall is an operation on the entities within scopes. TargetsOf names the entities
// the body affected, from its result; it may be nil.
type ScopeCall[T any] struct {
	Op        rbac.ScopeOp
	Scopes    []entity.RuntimeID
	TargetsOf func(T) []entity.RuntimeID
	Body      Body[T]
}

// RelationCall is an operation that relates entities. Ends are the entities the relations
// of the body touch, each needing the bit of the operation; a repeated end counts once.
type RelationCall[T any] struct {
	Op   rbac.RelationOp
	Ends []entity.RuntimeID
	Body Body[T]
}

// Scope runs the operation within scopes: the gate, the body and the audit entries, as
// one transaction. One scope the principal does not govern refuses all. The entries name
// each entity of TargetsOf, or one entry with no entity (the entity type of the operation)
// when there is none, and every entry names every scope. No scope is an error.
func Scope[T any](ctx context.Context, env Env, c ScopeCall[T]) (T, error) {
	var zero T
	r, err := begin(ctx, c.Op.Operation, audit.KindScope)
	if err != nil {
		return zero, err
	}
	if len(c.Scopes) == 0 {
		return zero, invalidInput(c.Op.Operation, "no scope is named")
	}
	return write(ctx, env, r, step[T]{
		scopes:    c.Scopes,
		targetsOf: c.TargetsOf,
		gate: func(ctx context.Context, tx pgx.Tx, _ []entity.RuntimeID) error {
			return env.Gate.Scope(ctx, tx, c.Op, c.Scopes)
		},
		body: c.Body,
	})
}

// Relation runs the operation that relates the entities of Ends: the gate (every end needs
// the bit), the body and one audit entry that names no entity and names each end once as
// its scopes, as one transaction. No end is an error.
func Relation[T any](ctx context.Context, env Env, c RelationCall[T]) (T, error) {
	var zero T
	r, err := begin(ctx, c.Op.Operation, audit.KindRelation)
	if err != nil {
		return zero, err
	}
	if len(c.Ends) == 0 {
		return zero, invalidInput(c.Op.Operation, "no entity is named")
	}
	ends := slices.Compact(slices.SortedFunc(slices.Values(c.Ends), compareRuntimeID))
	return write(ctx, env, r, step[T]{
		scopes: ends,
		gate: func(ctx context.Context, tx pgx.Tx, _ []entity.RuntimeID) error {
			return env.Gate.Relation(ctx, tx, c.Op, ends)
		},
		body: c.Body,
	})
}

func compareRuntimeID(a, b entity.RuntimeID) int {
	if c := cmp.Compare(a.Type, b.Type); c != 0 {
		return c
	}
	return bytes.Compare(a.UUID[:], b.UUID[:])
}
