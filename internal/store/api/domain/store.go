package domainstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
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

// Store runs the operations of the domain entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     domainRows
	global   entity.RuntimeID
	graph    *graph.Writer
	history  *history.Writer
	uses     *ingressuse.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[domain.Domain]
	orders   search.OrderMap[domain.OrderField]
	filters  search.FilterSpec[domain.Filter]

	registrySearcher *search.Searcher[domain.RegistryRelation]
	registryFilters  search.FilterSpec[domain.RegistryFilter]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("domain store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("domain store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("domain store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("domain store: Graph is required")
	case d.History == nil:
		return nil, errors.New("domain store: History is required")
	case d.Positions == nil:
		return nil, errors.New("domain store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("domain store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Domains,
		Entity:    domain.Type(),
		ID:        schema.DomainsID,
		CreatedAt: schema.DomainsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	registrySpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.DomainContainerRegistryRelations,
		Entity: domain.Type(),
		Key:    []schema.AnyCol{schema.DomainContainerRegistryRelationsDomainID, schema.DomainContainerRegistryRelationsNamespaceID},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		registrySearcher: search.New(registrySpec, registryScanner{}),
		registryFilters:  newRegistryFilters(),
		filters:          newFilters(),
		std:              standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		global:           d.Gate.GlobalID(),
		graph:            d.Graph,
		history:          d.History,
		q:                sqlgen.New(),
		uses:             ingressuse.New(),
		spec:             spec,
		searcher:         search.New(spec, domainScanner{}),
		orders: search.OrderMap[domain.OrderField]{
			domain.OrderCreatedAt: search.Col(schema.DomainsCreatedAt),
			domain.OrderUpdatedAt: search.Col(schema.DomainsUpdatedAt),
			domain.OrderName:      search.Col(schema.DomainsName),
		},
	}
	s.rows = domainRows{s: s}
	return s, nil
}

// toDomain converts a row of a query. The row types of the queries have the same fields.
func toDomain(r sqlgen.GetDomainRow) domain.Domain {
	d := domain.Domain{
		ID:               r.ID,
		Name:             r.Name,
		IsDefault:        r.IsDefault,
		ResourcePolicyID: r.ResourcePolicyID,
		DesiredState:     lifecycle.DesiredState(r.DesiredState.String),
		State:            lifecycle.State(r.State),
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}
	if r.Description.Valid {
		desc := r.Description.String
		d.Description = &desc
	}
	return d
}

// searchColumns are the columns domainScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DomainsID, schema.DomainsName, schema.DomainsDescription, schema.DomainsIsDefault, schema.DomainsResourcePolicyID,
		schema.DomainsDesiredState, schema.DomainsState, schema.DomainsCreatedAt, schema.DomainsUpdatedAt,
	}
}

// domainScanner reads a row of domains.
type domainScanner struct{}

func (domainScanner) Scan(r search.Row) (domain.Domain, error) {
	var d domain.Domain
	var desired *string
	var state string
	if err := r.Scan(&d.ID, &d.Name, &d.Description, &d.IsDefault, &d.ResourcePolicyID, &desired, &state, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return domain.Domain{}, err
	}
	if desired != nil {
		d.DesiredState = lifecycle.DesiredState(*desired)
	}
	d.State = lifecycle.State(state)
	return d, nil
}
