package domainstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	"github.com/lablup/backend.ai/internal/store/postgres/history"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/service/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool, which every write uses, and the standby pool a read
	// declared ReadStandby may use.
	Pools   *postgres.Pools
	Gate    *rbacstore.Gate
	Audit   audit.Recorder
	Graph   *graph.Writer
	History *history.Writer
	// Positions records the write positions after the commit of a write.
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup Waker
}

// Waker marks that the reconciler of an entity type has work. Notify returns at once.
type Waker interface {
	Notify(t entity.Type)
}

// Store runs the operations of the domain entity. Build it with New.
type Store struct {
	env      operate.Env
	global   entity.RuntimeID
	graph    *graph.Writer
	history  *history.Writer
	wakeup   Waker
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[domain.Domain]
	orders   search.OrderMap[domain.OrderField]

	registrySearcher *search.Searcher[domain.RegistryRelation]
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
	spec, err := search.NewSpec(schema.Domains,
		search.WithEntity(domain.Type()),
		search.WithID(schema.DomainsID),
		search.WithCreatedAt(schema.DomainsCreatedAt),
	)
	if err != nil {
		return nil, err
	}
	registrySpec, err := search.NewSpec(schema.DomainContainerRegistryRelations,
		search.WithEntity(domain.Type()),
		search.WithKey(schema.DomainContainerRegistryRelationsDomainID, schema.DomainContainerRegistryRelationsContainerRegistryID),
	)
	if err != nil {
		return nil, err
	}
	return &Store{
		registrySearcher: search.New(registrySpec, scanRegistryRelation),
		env:              operate.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		global:           d.Gate.GlobalID(),
		graph:            d.Graph,
		history:          d.History,
		wakeup:           d.Wakeup,
		q:                sqlgen.New(),
		spec:             spec,
		searcher:         search.New(spec, scanRow),
		orders: search.OrderMap[domain.OrderField]{
			domain.OrderCreatedAt: search.Col(schema.DomainsCreatedAt),
			domain.OrderUpdatedAt: search.Col(schema.DomainsUpdatedAt),
			domain.OrderName:      search.Col(schema.DomainsName),
		},
	}, nil
}

// toDomain converts a row of a query. The row types of the queries have the same fields.
func toDomain(r sqlgen.GetDomainRow) domain.Domain {
	d := domain.Domain{
		ID:           r.ID,
		Name:         r.Name,
		IsDefault:    r.IsDefault,
		DesiredState: lifecycle.DesiredState(r.DesiredState.String),
		State:        lifecycle.State(r.State),
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}
	if r.Description.Valid {
		desc := r.Description.String
		d.Description = &desc
	}
	return d
}

// searchColumns are the columns scanRow reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DomainsID, schema.DomainsName, schema.DomainsDescription, schema.DomainsIsDefault,
		schema.DomainsDesiredState, schema.DomainsState, schema.DomainsCreatedAt, schema.DomainsUpdatedAt,
	}
}

func scanRow(r search.Row) (domain.Domain, error) {
	var d domain.Domain
	var desired *string
	var state string
	if err := r.Scan(&d.ID, &d.Name, &d.Description, &d.IsDefault, &desired, &state, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return domain.Domain{}, err
	}
	if desired != nil {
		d.DesiredState = lifecycle.DesiredState(*desired)
	}
	d.State = lifecycle.State(state)
	return d, nil
}
