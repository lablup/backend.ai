package ingressgatewaygroupstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgatewaygroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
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

// Store runs the operations of the ingress gateway group. Build it with New.
type Store struct {
	std    standard.Env
	rows   groupRows
	graph  *graph.Writer
	global entity.RuntimeID
	q      *sqlgen.Queries
	uses   *ingressuse.Writer

	spec     *search.Spec
	searcher *search.Searcher[ingressgatewaygroup.IngressGatewayGroup]
	orders   search.OrderMap[ingressgatewaygroup.OrderField]
	filters  search.FilterSpec[ingressgatewaygroup.Filter]
	// relationSpec is the spec of the relation table, which SearchDomains and SearchProjects read.
	relationSpec *search.Spec
	domains      holderSearch[entity.DomainKind]
	projects     holderSearch[entity.ProjectKind]
}

// New returns the Store. It builds the sqlc queries.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("ingress gateway group store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("ingress gateway group store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("ingress gateway group store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("ingress gateway group store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("ingress gateway group store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.IngressGatewayGroups, Entity: ingressgatewaygroup.Type(),
		ID: schema.IngressGatewayGroupsID, CreatedAt: schema.IngressGatewayGroupsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	relationSpec, err := newRelationSpec()
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:    standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:  d.Graph,
		global: d.Gate.GlobalID(),
		q:      sqlgen.New(),
		uses:   ingressuse.New(),

		spec:     spec,
		searcher: search.New(spec, groupScanner{}),
		orders: search.OrderMap[ingressgatewaygroup.OrderField]{
			ingressgatewaygroup.OrderName:      search.Col(schema.IngressGatewayGroupsName),
			ingressgatewaygroup.OrderCreatedAt: search.Col(schema.IngressGatewayGroupsCreatedAt),
		},
		filters: filterSpec(),

		relationSpec: relationSpec,
		domains:      newHolderSearch[entity.DomainKind](relationSpec),
		projects:     newHolderSearch[entity.ProjectKind](relationSpec),
	}
	s.rows = groupRows{s: s}
	return s, nil
}
