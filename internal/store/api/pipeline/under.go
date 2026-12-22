package pipeline

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// UnderReader is the body of ReadUnder.
type UnderReader[T any] interface {
	ReadTarget() db.ReadTarget
	// Read answers the list under the parent, which g.Scopes holds when the gate passed it.
	Read(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}

// Under is the gate of ReadUnder: the operation and the scope of the list.
type Under struct {
	Op rbac.ScopeOp
	// Also is as rbac.ScopeEachRequirement.Also.
	Also    []rbac.ScopeOp
	Parents []entity.RuntimeID
}

// ReadUnder runs the read of a list field under one parent (a project, a user, a vfolder).
// The gate is the bit of op in the parent as a scope, as for the scoped search of the list. A
// parent in which the acting user lacks the bit is not an error: the answer is an empty page.
// u.Parents is the scope of the list and must name exactly one parent, else it is InvalidInput.
// It runs no References.
func ReadUnder[E any](ctx context.Context, env Env, u Under, r UnderReader[query.Result[E]]) (query.Result[E], error) {
	if len(u.Parents) != 1 {
		return query.Result[E]{}, invalidInput(u.Op.Operation, "name exactly one parent")
	}
	lists, err := ReadScopeEach[underParent, query.Result[E]](ctx, env, underRead[E]{op: u.Op, also: u.Also, parent: underParent{id: u.Parents[0]}, r: r})
	if err != nil {
		return query.Result[E]{}, err
	}
	return lists[0], nil
}

// underParent is the one parent of ReadUnder.
type underParent struct{ id entity.RuntimeID }

func (p underParent) Runtime() entity.RuntimeID { return p.id }

type underRead[E any] struct {
	op     rbac.ScopeOp
	also   []rbac.ScopeOp
	parent underParent
	r      UnderReader[query.Result[E]]
}

func (u underRead[E]) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: u.op, Also: u.also}
}
func (u underRead[E]) ReadTarget() db.ReadTarget { return u.r.ReadTarget() }
func (u underRead[E]) Parents() []underParent    { return []underParent{u.parent} }

func (underRead[E]) Empty(underParent) query.Result[E] { return query.Result[E]{Items: []E{}} }

func (u underRead[E]) Read(ctx context.Context, tx pgx.Tx, g Granted) ([]query.Result[E], error) {
	res, err := u.r.Read(ctx, tx, g)
	if err != nil {
		return nil, err
	}
	return []query.Result[E]{res}, nil
}
