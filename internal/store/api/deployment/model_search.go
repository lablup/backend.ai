package deploymentstore

import (
	"context"

	"github.com/google/uuid"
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
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// modelScanner reads a row of model_deployments. The current revision is filled after the page.
type modelScanner struct{}

func (modelScanner) Scan(r search.Row) (deployment.ModelDeployment, error) {
	var m deployment.ModelDeployment
	err := r.Scan(&m.ID, &m.CreatedAt)
	return m, err
}

// initModels builds the search of model deployments. A model deployment is in a scope when the
// deployment of the same id is, and an order by a column of the deployment joins it.
func (s *Store) initModels() error {
	link := func(scope schema.AnyCol) search.ScopeLink {
		return search.ScopeLink{Key: schema.DeploymentsID, Scope: scope}
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ModelDeployments, Entity: modeldeployment.Kind{}.Type(), ID: schema.ModelDeploymentsID,
		CreatedAt: schema.ModelDeploymentsCreatedAt,
		ScopeLinks: map[entity.Type]search.ScopeLink{
			entity.DomainKind{}.Type():  link(schema.DeploymentsDomainID),
			entity.ProjectKind{}.Type(): link(schema.DeploymentsProjectID),
			entity.UserKind{}.Type():    link(schema.DeploymentsOwnerID),
		},
		Joins: []search.Join{{Local: schema.ModelDeploymentsID, Remote: schema.DeploymentsID}},
	})
	if err != nil {
		return err
	}
	s.modelSpec, s.modelSearcher = spec, search.New(spec, modelScanner{})
	s.modelOrders = search.OrderMap[deployment.OrderField]{
		deployment.OrderCreatedAt:    search.Col(schema.ModelDeploymentsCreatedAt),
		deployment.OrderUpdatedAt:    search.Col(schema.DeploymentsUpdatedAt),
		deployment.OrderName:         search.Col(schema.DeploymentsName),
		deployment.OrderState:        search.Col(schema.DeploymentsState),
		deployment.OrderTerminatedAt: search.NullableCol(schema.DeploymentsTerminatedAt),
	}
	return nil
}

func (modelRows) SearchOp() rbac.GlobalOp { return deployment.SearchModelOperation() }

func (r modelRows) Searcher() *search.Searcher[deployment.ModelDeployment] { return r.s.modelSearcher }

func (r modelRows) SearchQuery(in deployment.ModelSearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.modelSpec, r.s.modelOrders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	columns := []schema.AnyCol{schema.ModelDeploymentsID, schema.ModelDeploymentsCreatedAt}
	return search.Query{Where: modelCond(in.Filter), Order: order, Page: in.Page, Columns: columns, Skip: in.Skip}, nil
}

// Fill sets the current model revision of each model deployment of a page, read in one
// statement.
func (r modelRows) Fill(ctx context.Context, tx pgx.Tx, items []deployment.ModelDeployment) error {
	ids := make([]uuid.UUID, len(items))
	for i, m := range items {
		ids[i] = m.ID.UUID()
	}
	rows, err := r.s.q.GetModelDeployments(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, r.Type(), errcode.Search)
	}
	current := make(map[uuid.UUID]uuid.UUID, len(rows))
	for _, row := range rows {
		if row.CurrentRevisionID.Valid {
			current[row.ID.UUID()] = row.CurrentRevisionID.UUID
		}
	}
	for i := range items {
		if c, ok := current[items[i].ID.UUID()]; ok {
			id := entity.NewFieldID[deployment.ModelRevisionKind](c)
			items[i].CurrentRevisionID = &id
		}
	}
	return nil
}

// GlobalSearchModels searches the model deployments of the whole table (a superadmin or a
// monitor).
func (s *Store) GlobalSearchModels(ctx context.Context, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error) {
	return standard.GlobalSearch(ctx, s.std, modelRows{s: s}, in)
}

// ScopedSearchModels searches the model deployments of the domains, projects and users of the
// scope. A user scope is the model deployments whose deployment the user owns. The caller needs
// the READ of model deployments in every scope: one scope without it refuses the whole request.
func (s *Store) ScopedSearchModels(ctx context.Context, scope deployment.Scope, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedModelSearchRead{rows: modelRows{s: s}, scopes: scope.Runtime(), in: in})
}

// MySearchModels is the ScopedSearchModels of the user scope of the acting user.
func (s *Store) MySearchModels(ctx context.Context, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error) {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[deployment.ModelDeployment]{}, errcode.NewEntity(modeldeployment.Kind{}.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearchModels(ctx, deployment.Scope{Users: []entity.UserID{actor.ID}}, in)
}

type scopedModelSearchRead struct {
	rows   modelRows
	scopes []entity.RuntimeID
	in     deployment.ModelSearchInput
}

func (r scopedModelSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: deployment.ScopedSearchModelOperation(), Scopes: r.scopes}
}

func (scopedModelSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedModelSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[deployment.ModelDeployment], error) {
	q, err := r.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[deployment.ModelDeployment]{}, err
	}
	res, err := r.rows.Searcher().Scoped(ctx, tx, r.scopes, q)
	if err != nil {
		return query.Result[deployment.ModelDeployment]{}, err
	}
	if len(res.Items) > 0 {
		if err := r.rows.Fill(ctx, tx, res.Items); err != nil {
			return query.Result[deployment.ModelDeployment]{}, err
		}
	}
	return res, nil
}

// GlobalAggregateModels counts the model deployments of the whole table, in total and for each
// group (a superadmin or a monitor).
func (s *Store) GlobalAggregateModels(ctx context.Context, in deployment.ModelAggregateInput) (query.AggregateResult, error) {
	req := rbac.GlobalRequirement{Op: deployment.AggregateModelOperation()}
	return pipeline.Read(ctx, s.std.Pipeline, modelAggregateRead{s: s, in: in, req: req})
}

// ScopedAggregateModels aggregates the model deployments of each scope, one answer for each
// scope in the order of scopes. A scope the acting user may not read has Err and no values, and
// does not refuse the others.
func (s *Store) ScopedAggregateModels(ctx context.Context, scopes []deployment.Scope, in deployment.ModelAggregateInput) ([]deployment.ScopedAggregate, error) {
	if len(scopes) == 0 || len(scopes) > deployment.MaxBulkItems {
		return nil, errcode.NewEntity(modeldeployment.Kind{}.Type(), errcode.Search, errcode.InvalidInput).WithMsg("an aggregate takes from 1 to 100 scopes")
	}
	out := make([]deployment.ScopedAggregate, len(scopes))
	for i, sc := range scopes {
		req := rbac.ScopeRequirement{Op: deployment.ScopedAggregateModelOperation(), Scopes: sc.Runtime()}
		res, err := pipeline.Read(ctx, s.std.Pipeline, modelAggregateRead{s: s, in: in, scopes: sc.Runtime(), req: req})
		out[i] = deployment.ScopedAggregate{Scope: sc, Result: res, Err: err}
	}
	return out, nil
}

// modelAggregateRead is the read of the aggregates. scopes is nil for the whole table.
type modelAggregateRead struct {
	s      *Store
	in     deployment.ModelAggregateInput
	scopes []entity.RuntimeID
	req    rbac.Requirement
}

func (r modelAggregateRead) Requirement() rbac.Requirement { return r.req }

func (modelAggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r modelAggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	groups, err := modelGroups(r.in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(deployment.AggregateInput{GroupBy: r.in.GroupBy, Order: r.in.Order})
	if err != nil {
		return query.AggregateResult{}, err
	}
	where := modelCond(r.in.Filter)
	if r.scopes != nil {
		where = search.And(where, modelScopeCond(r.scopes))
	}
	return r.s.modelSpec.Aggregate(ctx, tx, search.AggregateQuery{Where: where, Groups: groups, Order: order, Limit: r.in.Limit})
}

// modelGroups is aggregateGroups on the rows of model_deployments: the creation time is that of
// the model deployment and the other fields are columns of its deployment.
func modelGroups(in []query.Group[deployment.GroupField]) ([]search.Group, error) {
	out, err := aggregateGroups(in)
	if err != nil {
		return nil, err
	}
	for i, g := range in {
		if g.Field == deployment.GroupByCreatedAt {
			out[i] = search.TimeGroup(schema.ModelDeploymentsCreatedAt, *g.Interval, *g.Timezone)
			continue
		}
		out[i] = search.ToManyGroup(schema.DeploymentsID, out[i])
	}
	return out, nil
}

// modelScopeCond holds for the model deployments whose deployment is in one of the scopes.
func modelScopeCond(scopes []entity.RuntimeID) search.Cond {
	return ownedDeployment(scopeCond(scopes))
}

// ownedDeployment holds for the model deployments whose deployment matches where.
func ownedDeployment(where search.Cond) search.Cond {
	return search.Reach([]search.Link{{Child: schema.DeploymentsID, Parent: schema.ModelDeploymentsID, ID: schema.DeploymentsID}}, where)
}

// currentRevision is the relation to the current model revision: the model revision the current
// deployment revision of the primary replica group of the deployment was made from.
func currentRevision() search.Relation[deployment.ModelRevisionFilter] {
	return search.NewRelation(currentRevisionCond,
		search.Link{Child: schema.DeploymentsID, Parent: schema.ModelDeploymentsID},
		search.Link{Child: schema.ReplicaGroupsID, Parent: schema.DeploymentsPrimaryReplicaGroupID},
		search.Link{Child: schema.ModelRevisionsDeploymentRevisionID, Parent: schema.ReplicaGroupsCurrentRevisionID},
	)
}

func currentRevisionCond(f deployment.ModelRevisionFilter) search.Cond {
	var cs []search.Cond
	if f.ModelVFolderID != nil {
		cs = append(cs, nullableUUIDCond(schema.ModelRevisionsModelVfolderID, *f.ModelVFolderID))
	}
	if f.RuntimeVariantID != nil {
		cs = append(cs, nullableUUIDCond(schema.ModelRevisionsRuntimeVariantID, *f.RuntimeVariantID))
	}
	return search.And(cs...)
}

// modelCond turns a filter of model deployments into a condition.
func modelCond(f deployment.ModelFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ModelDeploymentsID, *f.EntityID))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ModelDeploymentsCreatedAt, *f.CreatedAt))
	}
	// A condition that holds for every row is not wrapped, so an empty condition of an OR or a
	// NOT is rejected as in the deployment search.
	if cond := filterCond(f.Deployment); !cond.IsZero() {
		cs = append(cs, ownedDeployment(cond))
	}
	if f.CurrentRevision != nil {
		cs = append(cs, currentRevision().Cond(*f.CurrentRevision))
	}
	if f.And != nil {
		cs = append(cs, search.And(mapConds(f.And, modelCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(mapConds(f.Or, modelCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(mapConds(f.Not, modelCond)...)))
	}
	return search.And(cs...)
}
