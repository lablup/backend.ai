package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch searches the deployments of the domains, projects and users of the scope. A
// user scope is the deployments the user owns. The caller needs the READ of deployments or of
// model deployments in every scope: one scope with neither refuses the whole request. A scope
// shows the deployments of the READ it holds (heldCond). It reads from the standby when
// the standby replayed the write positions of the request and fills the current revision.
func (s *Store) ScopedSearch(ctx context.Context, scope deployment.Scope, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, scopes: scope.Runtime(), in: in})
}

// MySearch searches the deployments the acting user owns: the ScopedSearch of the user scope
// of the acting user.
func (s *Store) MySearch(ctx context.Context, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[deployment.Deployment]{}, errcode.NewEntity(deployment.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearch(ctx, deployment.Scope{Users: []entity.UserID{actor.ID}}, in)
}

type scopedSearchRead struct {
	s      *Store
	scopes []entity.RuntimeID
	in     deployment.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	return scopedRequirement(deployment.ScopedSearchOperation(), r.scopes)
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[deployment.Deployment], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	q.Where = search.And(q.Where, heldCond(g.Held))
	res, err := r.s.searcher.Scoped(ctx, tx, r.scopes, q)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	if len(res.Items) > 0 {
		if err := r.s.rows.Fill(ctx, tx, res.Items); err != nil {
			return query.Result[deployment.Deployment]{}, err
		}
	}
	return res, nil
}

// GlobalAggregate counts the deployments of the whole table, in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, so
// the total is the total of a search with the same filter. One statement reads the total and
// the groups.
func (s *Store) GlobalAggregate(ctx context.Context, in deployment.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in, req: globalRequirement(deployment.AggregateOperation())})
}

// ScopedAggregate aggregates the deployments of each scope, one answer for each scope in the
// order of scopes. A scope the acting user may not read has Err and no values, and does not
// refuse the others.
func (s *Store) ScopedAggregate(ctx context.Context, scopes []deployment.Scope, in deployment.AggregateInput) ([]deployment.ScopedAggregate, error) {
	if len(scopes) == 0 || len(scopes) > deployment.MaxBulkItems {
		return nil, errcode.NewEntity(deployment.Type(), errcode.Search, errcode.InvalidInput).WithMsg("an aggregate takes from 1 to 100 scopes")
	}
	out := make([]deployment.ScopedAggregate, len(scopes))
	for i, sc := range scopes {
		run := aggregateRead{s: s, in: in, scopes: sc.Runtime(), req: scopedRequirement(deployment.ScopedAggregateOperation(), sc.Runtime())}
		res, err := pipeline.Read(ctx, s.std.Pipeline, run)
		out[i] = deployment.ScopedAggregate{Scope: sc, Result: res, Err: err}
	}
	return out, nil
}

// aggregateRead is the read of the aggregates. scope is nil for the whole table.
type aggregateRead struct {
	s      *Store
	in     deployment.AggregateInput
	scopes []entity.RuntimeID
	req    rbac.Requirement
}

func (r aggregateRead) Requirement() rbac.Requirement { return r.req }

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.AggregateResult, error) {
	groups, err := aggregateGroups(r.in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	where := filterCond(r.in.Filter)
	if r.scopes != nil {
		where = search.And(where, heldCond(g.Held))
	} else if cond, all := ownerCond(g.Held); !all {
		where = search.And(where, cond)
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{Where: where, Groups: groups, Order: order, Limit: r.in.Limit})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(deployment.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// aggregateGroups maps the group fields of a request to the columns. A time field needs an
// interval and a time zone, and any other field takes neither.
func aggregateGroups(in []query.Group[deployment.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Field.IsTime() != (g.Interval != nil) || g.Field.IsTime() != (g.Timezone != nil) {
			return nil, invalidSearch("a time group takes an interval and a time zone, and any other group takes neither")
		}
		switch g.Field {
		case deployment.GroupByState:
			out[i] = search.TextGroup(schema.DeploymentsState)
		case deployment.GroupByDesiredState:
			out[i] = search.TextGroup(schema.DeploymentsDesiredState)
		case deployment.GroupByStrategy:
			out[i] = search.TextGroup(schema.DeploymentsStrategy)
		case deployment.GroupByCreatedAt:
			out[i] = search.TimeGroup(schema.DeploymentsCreatedAt, *g.Interval, *g.Timezone)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

// partField is the group field a key part of an aggregate order names.
func partField(p deployment.AggregatePart) (deployment.GroupField, bool) {
	switch p {
	case deployment.PartState:
		return deployment.GroupByState, true
	case deployment.PartDesiredState:
		return deployment.GroupByDesiredState, true
	case deployment.PartStrategy:
		return deployment.GroupByStrategy, true
	case deployment.PartCreatedAt:
		return deployment.GroupByCreatedAt, true
	case deployment.PartCount:
		return 0, false
	}
	return 0, false
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in deployment.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		if o.Field == deployment.PartCount {
			ao.By = query.ByCount
			out[i] = ao
			continue
		}
		field, ok := partField(o.Field)
		if !ok {
			return nil, invalidSearch("unknown order part")
		}
		idx := -1
		for j, g := range in.GroupBy {
			if g.Field == field {
				idx = j
			}
		}
		if idx < 0 {
			return nil, invalidSearch("an order by a group key needs the field in groupBy")
		}
		ao.By, ao.Index = query.ByKey, idx
		out[i] = ao
	}
	return out, nil
}

// globalRequirement passes with the global READ of deployments or of model deployments.
func globalRequirement(op rbac.GlobalOp) rbac.GlobalRequirement {
	return rbac.GlobalRequirement{Op: op, Also: []rbac.GlobalOp{deployment.OwnedGlobalOperation(op)}}
}

// ownerCond holds for the deployments of the granted READs, by managed_by. all is true when
// both are granted, where no condition is needed.
func ownerCond(held map[entity.Type][]entity.RuntimeID) (cond search.Cond, all bool) {
	_, generic := held[deployment.Type()]
	_, owned := held[modeldeployment.Kind{}.Type()]
	switch {
	case generic && owned:
		return search.Cond{}, true
	case owned:
		return search.Eq(schema.DeploymentsManagedBy, string(deployment.ManagerModelDeployment)), false
	case generic:
		return search.IsNull(schema.DeploymentsManagedBy), false
	}
	return search.Invalid("no READ is granted"), false
}

// globalSearchRead is the search of the deployments of the whole table.
type globalSearchRead struct {
	s  *Store
	in deployment.SearchInput
}

func (r globalSearchRead) Requirement() rbac.Requirement {
	return globalRequirement(r.s.rows.SearchOp())
}

func (globalSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r globalSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[deployment.Deployment], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	if cond, all := ownerCond(g.Held); !all {
		q.Where = search.And(q.Where, cond)
	}
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	if len(res.Items) > 0 {
		if err := r.s.rows.Fill(ctx, tx, res.Items); err != nil {
			return query.Result[deployment.Deployment]{}, err
		}
	}
	return res, nil
}

// scopedRequirement passes a scope with the READ of deployments or of model deployments.
func scopedRequirement(op rbac.ScopeOp, scopes []entity.RuntimeID) rbac.ScopeRequirement {
	return rbac.ScopeRequirement{Op: op, Also: []rbac.ScopeOp{deployment.OwnedOperation(op)}, Scopes: scopes}
}

// heldCond holds for the deployments the granted scopes show: a deployment nothing owns in a
// scope with the READ of deployments, and one a model deployment owns in a scope with the READ
// of model deployments.
func heldCond(held map[entity.Type][]entity.RuntimeID) search.Cond {
	var cs []search.Cond
	if scopes := held[deployment.Type()]; len(scopes) > 0 {
		cs = append(cs, search.And(search.IsNull(schema.DeploymentsManagedBy), scopeCond(scopes)))
	}
	if scopes := held[modeldeployment.Kind{}.Type()]; len(scopes) > 0 {
		cs = append(cs, search.And(search.Eq(schema.DeploymentsManagedBy, string(deployment.ManagerModelDeployment)), scopeCond(scopes)))
	}
	return search.Or(cs...)
}

// scopeCond holds for the deployments of any of the scopes: the domain, the project or the
// owner.
func scopeCond(scopes []entity.RuntimeID) search.Cond {
	cs := make([]search.Cond, 0, len(scopes))
	for _, sc := range scopes {
		switch sc.Type {
		case entity.DomainKind{}.Type():
			cs = append(cs, search.Eq(schema.DeploymentsDomainID, entity.NewID[entity.DomainKind](sc.UUID)))
		case entity.ProjectKind{}.Type():
			cs = append(cs, search.Eq(schema.DeploymentsProjectID, entity.NewID[entity.ProjectKind](sc.UUID)))
		case entity.UserKind{}.Type():
			cs = append(cs, search.Eq(schema.DeploymentsOwnerID, entity.NewID[entity.UserKind](sc.UUID)))
		}
	}
	return search.Or(cs...)
}
