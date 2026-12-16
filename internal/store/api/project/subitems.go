package projectstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// The deployments and the networks of a project are rows of tables the project does not own.
// This store reads them for the lists of the project, with its own spec and scanner of each
// table; the stores of those entities do not take part.

// deploymentSearch is the spec, the searcher and the orders of the deployments table.
type deploymentSearch struct {
	spec     *search.Spec
	searcher *search.Searcher[deployment.Deployment]
	orders   search.OrderMap[deployment.OrderField]
}

func newDeploymentSearch() (deploymentSearch, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Deployments,
		Entity:    entity.DeploymentKind{}.Type(),
		ID:        schema.DeploymentsID,
		CreatedAt: schema.DeploymentsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{project.Type(): schema.DeploymentsProjectID},
	})
	if err != nil {
		return deploymentSearch{}, err
	}
	return deploymentSearch{
		spec:     spec,
		searcher: search.New(spec, deploymentScanner{}),
		orders: search.OrderMap[deployment.OrderField]{
			deployment.OrderCreatedAt:    search.Col(schema.DeploymentsCreatedAt),
			deployment.OrderUpdatedAt:    search.Col(schema.DeploymentsUpdatedAt),
			deployment.OrderName:         search.Col(schema.DeploymentsName),
			deployment.OrderState:        search.Col(schema.DeploymentsState),
			deployment.OrderTerminatedAt: search.NullableCol(schema.DeploymentsTerminatedAt),
		},
	}, nil
}

// SearchDeployments searches the deployments of a project. The caller needs the READ of the
// deployments in the project. A read records no audit entry.
func (s *Store) SearchDeployments(ctx context.Context, id entity.ProjectID, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	return pipeline.Read(ctx, s.std.Pipeline, deploymentsRead{s: s, id: id, in: in})
}

type deploymentsRead struct {
	s  *Store
	id entity.ProjectID
	in deployment.SearchInput
}

func (r deploymentsRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: project.SearchDeploymentsOperation(), Scopes: []entity.RuntimeID{r.id.Runtime()}}
}

func (deploymentsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r deploymentsRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[deployment.Deployment], error) {
	d := r.s.deployments
	order, err := search.Resolve(d.spec, d.orders, r.in.Order)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	q := search.Query{Where: deploymentCond(r.in.Filter), Order: order, Page: r.in.Page, Columns: deploymentColumns(), Skip: r.in.Skip}
	res, err := d.searcher.Scoped(ctx, tx, g.Scopes, q)
	if err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	if len(res.Items) == 0 {
		return res, nil
	}
	ids := make([]uuid.UUID, len(res.Items))
	for i, it := range res.Items {
		ids[i] = it.ID.UUID()
	}
	revs, err := r.s.q.ListCurrentRevisionsOfDeployments(ctx, tx, ids)
	if err != nil {
		return query.Result[deployment.Deployment]{}, db.TranslateError(err, entity.DeploymentKind{}.Type(), errcode.Search)
	}
	current := make(map[uuid.UUID]uuid.UUID, len(revs))
	for _, rev := range revs {
		current[rev.ID.UUID()] = rev.CurrentRevisionID.UUID
	}
	for i := range res.Items {
		if id, ok := current[res.Items[i].ID.UUID()]; ok {
			res.Items[i].CurrentRevisionID = &id
		}
	}
	return res, nil
}

// deploymentCond turns a filter into a condition: the conditions that are set apply together.
func deploymentCond(f deployment.Filter) search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.DeploymentsID, f.EntityID, false)...)
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DeploymentsName, *f.Name))
	}
	cs = append(cs, uuidConds(schema.DeploymentsDomainID, f.DomainID, false)...)
	cs = append(cs, uuidConds(schema.DeploymentsProjectID, f.ProjectID, false)...)
	cs = append(cs, uuidConds(schema.DeploymentsResourceGroupID, f.ResourceGroupID, false)...)
	cs = append(cs, uuidConds(schema.DeploymentsCreatorID, f.CreatorID, true)...)
	cs = append(cs, uuidConds(schema.DeploymentsOwnerID, f.OwnerID, false)...)
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.DeploymentsDesiredState, f.DesiredState, false))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.DeploymentsState, f.State, false))
	}
	if f.Strategy != nil {
		cs = append(cs, search.Match(schema.DeploymentsStrategy, *f.Strategy))
	}
	if f.OpenToPublic != nil {
		cs = append(cs, search.Eq(schema.DeploymentsOpenToPublic, *f.OpenToPublic))
	}
	if f.URL != nil {
		cs = append(cs, search.MatchNullable(schema.DeploymentsURL, *f.URL))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsUpdatedAt, *f.UpdatedAt))
	}
	if f.TerminatedAt != nil {
		cs = append(cs, nullableTime(schema.DeploymentsTerminatedAt, *f.TerminatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(deploymentConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(deploymentConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(deploymentConds(f.Not)...)))
	}
	return search.And(cs...)
}

func deploymentConds(fs []deployment.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = deploymentCond(f)
	}
	return out
}

// nullableTime is search.Time for a nullable column: a not-equals matches the NULL rows.
func nullableTime(col schema.Col[time.Time], f query.TimeFilter) search.Cond {
	if f.NotEquals == nil {
		return search.Time(col, f)
	}
	rest := f
	rest.NotEquals = nil
	notEquals := search.NotOrNull(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}))
	if rest == (query.TimeFilter{}) {
		return notEquals
	}
	return search.And(search.Time(col, rest), notEquals)
}

// deploymentColumns are the columns deploymentScanner reads, in order.
func deploymentColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeploymentsID, schema.DeploymentsName, schema.DeploymentsDomainID, schema.DeploymentsProjectID,
		schema.DeploymentsResourceGroupID, schema.DeploymentsCreatorID, schema.DeploymentsOwnerID, schema.DeploymentsTags,
		schema.DeploymentsDesiredState, schema.DeploymentsState, schema.DeploymentsTargetRevisionID,
		schema.DeploymentsPrimaryReplicaGroupID, schema.DeploymentsTargetReplicaGroupID, schema.DeploymentsReplicaCount,
		schema.DeploymentsDesiredReplicaCount, schema.DeploymentsOpenToPublic, schema.DeploymentsURL,
		schema.DeploymentsStrategy, schema.DeploymentsStrategySettings, schema.DeploymentsRevisionHistoryLimit,
		schema.DeploymentsDeployingTimeoutSeconds, schema.DeploymentsAgentSelectionPolicy, schema.DeploymentsCreatedAt,
		schema.DeploymentsUpdatedAt, schema.DeploymentsTerminatedAt,
	}
}

// deploymentScanner reads a row of deployments.
type deploymentScanner struct{}

func (deploymentScanner) Scan(r search.Row) (deployment.Deployment, error) {
	var d deployment.Deployment
	var desired, state, policy string
	var creator *entity.UserID
	if err := r.Scan(
		&d.ID, &d.Name, &d.DomainID, &d.ProjectID, &d.ResourceGroupID, &creator, &d.OwnerID, &d.Tags,
		&desired, &state, &d.TargetRevisionID, &d.PrimaryReplicaGroup, &d.TargetReplicaGroup, &d.ReplicaCount,
		&d.DesiredReplicaCount, &d.OpenToPublic, &d.URL, &d.Strategy, &d.StrategySettings, &d.RevisionHistoryLimit,
		&d.DeployingTimeoutSecs, &policy, &d.CreatedAt, &d.UpdatedAt, &d.TerminatedAt,
	); err != nil {
		return deployment.Deployment{}, err
	}
	d.CreatorID = creator
	d.DesiredState, d.State = deployment.DesiredState(desired), deployment.State(state)
	d.AgentSelectionPolicy = deployment.AgentSelectionPolicy(policy)
	return d, nil
}

// networkSearch is the spec, the searcher and the orders of the networks table.
type networkSearch struct {
	spec     *search.Spec
	searcher *search.Searcher[project.Network]
	orders   search.OrderMap[project.NetworkOrderField]
}

func newNetworkSearch() (networkSearch, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Networks,
		Entity:    entity.NetworkKind{}.Type(),
		ID:        schema.NetworksID,
		CreatedAt: schema.NetworksCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{project.Type(): schema.NetworksProjectID},
	})
	if err != nil {
		return networkSearch{}, err
	}
	return networkSearch{
		spec:     spec,
		searcher: search.New(spec, networkScanner{}),
		orders: search.OrderMap[project.NetworkOrderField]{
			project.NetworkOrderCreatedAt: search.Col(schema.NetworksCreatedAt),
			project.NetworkOrderUpdatedAt: search.Col(schema.NetworksUpdatedAt),
			project.NetworkOrderName:      search.Col(schema.NetworksName),
		},
	}, nil
}

// SearchNetworks searches the networks of a project. The caller needs the READ of the networks
// in the project. A search with no condition on the state returns the ready networks only. A
// read records no audit entry.
func (s *Store) SearchNetworks(ctx context.Context, id entity.ProjectID, in project.NetworksInput) (query.Result[project.Network], error) {
	return pipeline.Read(ctx, s.std.Pipeline, networksRead{s: s, id: id, in: in})
}

type networksRead struct {
	s  *Store
	id entity.ProjectID
	in project.NetworksInput
}

func (r networksRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: project.SearchNetworksOperation(), Scopes: []entity.RuntimeID{r.id.Runtime()}}
}

func (networksRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r networksRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[project.Network], error) {
	n := r.s.networks
	order, err := search.Resolve(n.spec, n.orders, r.in.Order)
	if err != nil {
		return query.Result[project.Network]{}, err
	}
	where := networkCond(r.in.Filter)
	if r.in.Filter.State == nil {
		where = search.And(where, search.Eq(schema.NetworksState, string(network.StateReady)))
	}
	q := search.Query{Where: where, Order: order, Page: r.in.Page, Columns: networkColumns(), Skip: r.in.Skip}
	return n.searcher.Scoped(ctx, tx, g.Scopes, q)
}

func networkCond(f project.NetworkFilter) search.Cond {
	var cs []search.Cond
	cs = append(cs, uuidConds(schema.NetworksID, f.EntityID, false)...)
	if f.Name != nil {
		cs = append(cs, search.Match(schema.NetworksName, *f.Name))
	}
	if f.Driver != nil {
		cs = append(cs, search.Match(schema.NetworksDriver, *f.Driver))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.NetworksState, f.State, false))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.NetworksCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.NetworksUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

func networkColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.NetworksID, schema.NetworksName, schema.NetworksDriver, schema.NetworksProjectID,
		schema.NetworksState, schema.NetworksDesiredState, schema.NetworksCreatedAt, schema.NetworksUpdatedAt,
	}
}

// networkScanner reads a row of networks.
type networkScanner struct{}

func (networkScanner) Scan(r search.Row) (project.Network, error) {
	var n project.Network
	if err := r.Scan(&n.ID, &n.Name, &n.Driver, &n.ProjectID, &n.State, &n.DesiredState, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return project.Network{}, err
	}
	return n, nil
}
