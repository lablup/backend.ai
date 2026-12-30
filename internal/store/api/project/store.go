package projectstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/project/internal/sqlgen"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool, which every write uses, and the standby pool a read
	// declared ReadStandby may use.
	Pools   *db.Pools
	Gate    *rbacstore.Gate
	Audit   audit.Recorder
	Graph   *graph.Writer
	History *history.Writer
	// Positions records the write positions after the commit of a write.
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the project entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     projectRows
	global   entity.RuntimeID
	graph    *graph.Writer
	history  *history.Writer
	uses     *ingressuse.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[project.Project]
	orders   search.OrderMap[project.OrderField]
	// deployments reads the rows of the deployments table that belong to a project.
	deployments deploymentSearch
	// addresses reads the ingress frontends of those deployments.
	addresses *ingressaddress.Reader
	// candidates list the related rows of a scoped search.
	candidates candidates
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("project store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("project store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("project store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("project store: Graph is required")
	case d.History == nil:
		return nil, errors.New("project store: History is required")
	case d.Positions == nil:
		return nil, errors.New("project store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("project store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Projects,
		Entity:    project.Type(),
		ID:        schema.ProjectsID,
		CreatedAt: schema.ProjectsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	deployments, err := newDeploymentSearch()
	if err != nil {
		return nil, err
	}
	cands, err := newCandidates()
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:       standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		global:    d.Gate.GlobalID(),
		graph:     d.Graph,
		history:   d.History,
		q:         sqlgen.New(),
		addresses: ingressaddress.New(),
		uses:      ingressuse.New(),
		spec:      spec,
		searcher:  search.New(spec, projectScanner{}),
		orders: search.OrderMap[project.OrderField]{
			project.OrderCreatedAt: search.Col(schema.ProjectsCreatedAt),
			project.OrderUpdatedAt: search.Col(schema.ProjectsUpdatedAt),
			project.OrderName:      search.Col(schema.ProjectsName),
		},
		deployments: deployments,
		candidates:  cands,
	}
	s.rows = projectRows{s: s}
	return s, nil
}

// toProject converts a row of a query. The row types of the queries have the same fields.
func toProject(r sqlgen.GetProjectRow) project.Project {
	p := project.Project{
		ID:               r.ID,
		Name:             r.Name,
		Type:             project.Kind(r.Type),
		DomainID:         r.DomainID,
		ResourcePolicyID: r.ResourcePolicyID,
		StoragePolicyID:  r.StoragePolicyID,
		StorageProfileID: r.StorageProfileID,
		SessionProfileID: r.SessionProfileID,
		CreatorID:        r.CreatorID,
		DesiredState:     lifecycle.DesiredState(r.DesiredState.String),
		State:            lifecycle.State(r.State),
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}
	if r.Description.Valid {
		v := r.Description.String
		p.Description = &v
	}
	if r.IntegrationName.Valid {
		v := r.IntegrationName.String
		p.IntegrationName = &v
	}
	return p
}

// searchColumns are the columns projectScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ProjectsID, schema.ProjectsName, schema.ProjectsDescription, schema.ProjectsIntegrationName,
		schema.ProjectsType, schema.ProjectsDomainID, schema.ProjectsCreatorID, schema.ProjectsResourcePolicyID,
		schema.ProjectsStoragePolicyID, schema.ProjectsStorageProfileID, schema.ProjectsSessionProfileID,
		schema.ProjectsDesiredState, schema.ProjectsState, schema.ProjectsCreatedAt, schema.ProjectsUpdatedAt,
	}
}

// projectScanner reads a row of projects.
type projectScanner struct{}

func (projectScanner) Scan(r search.Row) (project.Project, error) {
	var p project.Project
	var desired *string
	var kind, state string
	if err := r.Scan(&p.ID, &p.Name, &p.Description, &p.IntegrationName, &kind, &p.DomainID, &p.CreatorID,
		&p.ResourcePolicyID, &p.StoragePolicyID, &p.StorageProfileID, &p.SessionProfileID,
		&desired, &state, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return project.Project{}, err
	}
	if desired != nil {
		p.DesiredState = lifecycle.DesiredState(*desired)
	}
	p.Type, p.State = project.Kind(kind), lifecycle.State(state)
	return p, nil
}
