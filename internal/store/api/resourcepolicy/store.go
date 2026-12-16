package resourcepolicystore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
}

// Store runs the operations of the resource policy entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     policyRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[resourcepolicy.ResourcePolicy]
	orders   search.OrderMap[resourcepolicy.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("resource policy store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("resource policy store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("resource policy store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("resource policy store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("resource policy store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ResourcePolicies,
		Entity:    resourcepolicy.Type(),
		ID:        schema.ResourcePoliciesID,
		CreatedAt: schema.ResourcePoliciesCreatedAt,
		ScopeLinks: map[entity.Type]search.ScopeLink{
			entity.UserKind{}.Type():    {Key: schema.UsersResourcePolicyID, Scope: schema.UsersID},
			entity.ProjectKind{}.Type(): {Key: schema.ProjectsResourcePolicyID, Scope: schema.ProjectsID},
			entity.DomainKind{}.Type():  {Key: schema.DomainsResourcePolicyID, Scope: schema.DomainsID},
		},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[resourcepolicy.OrderField]{
			resourcepolicy.OrderCreatedAt: search.Col(schema.ResourcePoliciesCreatedAt),
			resourcepolicy.OrderName:      search.Col(schema.ResourcePoliciesName),
		},
	}
	s.rows = policyRows{s: s}
	return s, nil
}
