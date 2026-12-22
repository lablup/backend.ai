package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// childRead is the read of a search of the rows of a deployment. The gate is the requirement,
// and run reads the page in the transaction.
type childRead[T any] struct {
	req rbac.Requirement
	run func(ctx context.Context, tx pgx.Tx) (query.Result[T], error)
}

func (r childRead[T]) Requirement() rbac.Requirement { return r.req }

func (childRead[T]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r childRead[T]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[T], error) {
	return r.run(ctx, tx)
}

// adminChildRead is childRead for a search of the rows of the whole table: it shows the rows
// of the deployments the granted READs show.
type adminChildRead[T any] struct {
	op rbac.GlobalOp
	of searchOf[T]
	q  search.Query
	// parent is the column of the rows that names their deployment.
	parent schema.AnyCol
}

func (r adminChildRead[T]) Requirement() rbac.Requirement { return globalRequirement(r.op) }

func (adminChildRead[T]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r adminChildRead[T]) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[T], error) {
	q := r.q
	if cond, all := ownerCond(g.Held); !all {
		q.Where = search.And(q.Where, search.Reach([]search.Link{{Child: schema.DeploymentsID, Parent: r.parent, ID: schema.DeploymentsID}}, cond))
	}
	return r.of.global(q)(ctx, tx)
}

// searchOf is the search of the rows a spec describes, under one deployment (scope not nil) or
// in the whole table.
type searchOf[T any] struct {
	searcher *search.Searcher[T]
	// fill sets what the page rows do not hold, in one more statement; nil for none.
	fill func(ctx context.Context, tx pgx.Tx, items []T) error
}

// scoped reads the page of the rows of the scopes, which the gate allowed.
func (o searchOf[T]) scoped(scopes []entity.RuntimeID, q search.Query) func(context.Context, pgx.Tx) (query.Result[T], error) {
	return func(ctx context.Context, tx pgx.Tx) (query.Result[T], error) {
		res, err := o.searcher.Scoped(ctx, tx, scopes, q)
		return o.filled(ctx, tx, res, err)
	}
}

// global reads the page of the rows of the whole table.
func (o searchOf[T]) global(q search.Query) func(context.Context, pgx.Tx) (query.Result[T], error) {
	return func(ctx context.Context, tx pgx.Tx) (query.Result[T], error) {
		res, err := o.searcher.Global(ctx, tx, q)
		return o.filled(ctx, tx, res, err)
	}
}

func (o searchOf[T]) filled(ctx context.Context, tx pgx.Tx, res query.Result[T], err error) (query.Result[T], error) {
	if err != nil {
		return query.Result[T]{}, err
	}
	if o.fill != nil && len(res.Items) > 0 {
		if err := o.fill(ctx, tx, res.Items); err != nil {
			return query.Result[T]{}, err
		}
	}
	return res, nil
}

// uuidFilterCond turns a UUID filter on the column col into a condition. wrap makes the
// value of the column of an id; nullable makes the not operators match the NULL rows.
func uuidFilterCond[T comparable](col schema.Col[T], f query.UUIDFilter, wrap func(uuid.UUID) T, nullable bool) search.Cond {
	one := func(id uuid.UUID) search.Cond { return search.Eq(col, wrap(id)) }
	many := func(ids []uuid.UUID) search.Cond {
		if len(ids) == 0 {
			// An empty list matches no row: the nil id is on no row.
			return one(uuid.Nil)
		}
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = one(id)
		}
		return search.Or(cs...)
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, one(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(one(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, many(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(many(f.NotIn)))
	}
	return search.And(cs...)
}

func plainUUID(id uuid.UUID) uuid.UUID { return id }

// invalidChild is the invalid input of the search of the rows of a deployment.
func invalidChild(op errcode.Operation, msg string) error {
	return errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func toRuntime(id entity.DeploymentID) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} }
