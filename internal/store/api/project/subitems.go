package projectstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// The deployments of a project are rows of a table the project does not own. This store reads
// them for the list of the project, with its own spec and scanner; the deployment store does
// not take part.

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

// SearchDeployments searches the deployments of a project, the list field under a parent. The
// gate is the READ of deployments in the project, but a project in which the acting user
// lacks it has an empty page, not an error. A read records no audit entry.
func (s *Store) SearchDeployments(ctx context.Context, id entity.ProjectID, in deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: project.SearchDeploymentsOperation(), Parents: []entity.RuntimeID{id.Runtime()}}, deploymentsRead{s: s, id: id, in: in})
}

type deploymentsRead struct {
	s  *Store
	id entity.ProjectID
	in deployment.SearchInput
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
	if err := r.s.publishDeployments(ctx, tx, res.Items); err != nil {
		return query.Result[deployment.Deployment]{}, err
	}
	return res, nil
}

// publishDeployments sets the public setting, the route port and the address of each deployment
// of items from its ingress frontends, as the deployment store does
// (ingressfrontend.PublicAddressOf).
func (s *Store) publishDeployments(ctx context.Context, tx pgx.Tx, items []deployment.Deployment) error {
	ids := make([]uuid.UUID, len(items))
	for i, d := range items {
		ids[i] = d.ID.UUID()
	}
	frontends, err := s.addresses.Frontends(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, entity.DeploymentKind{}.Type(), errcode.Search)
	}
	for i := range items {
		of := frontends[items[i].ID.UUID()]
		publications := make([]ingressfrontend.Publication, len(of))
		for j, f := range of {
			publications[j] = ingressfrontend.Publication{
				ID: entity.NewFieldID[ingressentity.Kind](f.ID), Port: f.Port, Position: f.Position,
				Public: f.Public, PreviousPublic: f.PreviousPublic, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
			}
		}
		address := ingressfrontend.PublicAddressOf(publications)
		items[i].OpenToPublic, items[i].RoutePort, items[i].URL = address.OpenToPublic, address.Port, address.URL
	}
	return nil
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
	if f.ManagedBy != nil {
		cs = append(cs, enumCond(schema.DeploymentsManagedBy, f.ManagedBy, true))
	}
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
		cs = append(cs, openToPublicCond(*f.OpenToPublic))
	}
	if f.URL != nil {
		cs = append(cs, urlCond(*f.URL))
	}
	if f.Tags != nil {
		cs = append(cs, search.ArrayAny(schema.DeploymentsTags, *f.Tags))
	}
	if f.ReplicaCount != nil {
		cs = append(cs, search.Int(schema.DeploymentsReplicaCount, *f.ReplicaCount))
	}
	if f.DesiredReplicaCount != nil {
		cs = append(cs, search.IntNullable(schema.DeploymentsDesiredReplicaCount, *f.DesiredReplicaCount))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsUpdatedAt, *f.UpdatedAt))
	}
	if f.TerminatedAt != nil {
		cs = append(cs, search.TimeNullable(schema.DeploymentsTerminatedAt, *f.TerminatedAt))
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

// deploymentColumns are the columns deploymentScanner reads, in order.
func deploymentColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeploymentsID, schema.DeploymentsName, schema.DeploymentsDomainID, schema.DeploymentsProjectID,
		schema.DeploymentsResourceGroupID, schema.DeploymentsCreatorID, schema.DeploymentsOwnerID, schema.DeploymentsTags,
		schema.DeploymentsDesiredState, schema.DeploymentsState, schema.DeploymentsTargetRevisionID,
		schema.DeploymentsPrimaryReplicaGroupID, schema.DeploymentsTargetReplicaGroupID, schema.DeploymentsReplicaCount,
		schema.DeploymentsDesiredReplicaCount, schema.DeploymentsStrategy, schema.DeploymentsStrategySettings, schema.DeploymentsRevisionHistoryLimit,
		schema.DeploymentsDeployingTimeoutSeconds, schema.DeploymentsAgentSelectionPolicy, schema.DeploymentsManagedBy,
		schema.DeploymentsCreatedAt,
		schema.DeploymentsUpdatedAt, schema.DeploymentsTerminatedAt,
	}
}

// deploymentScanner reads a row of deployments.
type deploymentScanner struct{}

func (deploymentScanner) Scan(r search.Row) (deployment.Deployment, error) {
	var d deployment.Deployment
	var desired, state, policy string
	var creator *entity.UserID
	var managedBy *string
	if err := r.Scan(
		&d.ID, &d.Name, &d.DomainID, &d.ProjectID, &d.ResourceGroupID, &creator, &d.OwnerID, &d.Tags,
		&desired, &state, &d.TargetRevisionID, &d.PrimaryReplicaGroup, &d.TargetReplicaGroup, &d.ReplicaCount,
		&d.DesiredReplicaCount, &d.Strategy, &d.StrategySettings, &d.RevisionHistoryLimit,
		&d.DeployingTimeoutSecs, &policy, &managedBy, &d.CreatedAt, &d.UpdatedAt, &d.TerminatedAt,
	); err != nil {
		return deployment.Deployment{}, err
	}
	d.CreatorID = creator
	if managedBy != nil {
		m := deployment.Manager(*managedBy)
		d.ManagedBy = &m
	}
	d.DesiredState, d.State = deployment.DesiredState(desired), deployment.State(state)
	d.AgentSelectionPolicy = deployment.AgentSelectionPolicy(policy)
	return d, nil
}
