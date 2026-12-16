package networkstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	networksqlgen "github.com/lablup/backend.ai/internal/store/api/network/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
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
	// Wakeup is told after the commit of a request that the network reconciler has to act on.
	Wakeup standard.Waker
	// Driver is the name of the network driver of the server settings. A network is created with
	// it. Empty means a create is invalid.
	Driver string
}

// Store runs the operations of the network entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     networkRows
	graph    *graph.Writer
	history  *history.Writer
	objects  *runtimeobject.Writer
	driver   string
	q        *networksqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[network.Network]
	orders   search.OrderMap[network.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("network store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("network store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("network store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("network store: Graph is required")
	case d.History == nil:
		return nil, errors.New("network store: History is required")
	case d.Positions == nil:
		return nil, errors.New("network store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("network store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Networks,
		Entity:    network.Type(),
		ID:        schema.NetworksID,
		CreatedAt: schema.NetworksCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.ProjectKind{}.Type(): schema.NetworksProjectID},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		graph:    d.Graph,
		history:  d.History,
		objects:  runtimeobject.New(),
		driver:   d.Driver,
		q:        networksqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[network.OrderField]{
			network.OrderName:      search.Col(schema.NetworksName),
			network.OrderCreatedAt: search.Col(schema.NetworksCreatedAt),
			network.OrderUpdatedAt: search.Col(schema.NetworksUpdatedAt),
		},
	}
	s.rows = networkRows{s: s}
	return s, nil
}

// networkRow is the columns of a network as the statements of the store answer them.
type networkRow = networksqlgen.GetNetworkRow

func toNetwork(r networkRow) network.Network {
	return network.Network{
		ID: r.ID, Name: r.Name, Driver: r.Driver, ProjectID: r.ProjectID, DomainID: r.DomainID,
		State: network.State(r.State), DesiredState: network.DesiredState(r.DesiredState),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.NetworksID, schema.NetworksName, schema.NetworksDriver, schema.NetworksProjectID,
		schema.NetworksState, schema.NetworksDesiredState, schema.NetworksCreatedAt, schema.NetworksUpdatedAt,
	}
}

// scanner reads a row of networks. The domain is set by fill.
type scanner struct{}

func (scanner) Scan(r search.Row) (network.Network, error) {
	var n network.Network
	var state string
	var desired *string
	if err := r.Scan(&n.ID, &n.Name, &n.Driver, &n.ProjectID, &state, &desired, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return network.Network{}, err
	}
	n.State = network.State(state)
	if desired != nil {
		n.DesiredState = network.DesiredState(*desired)
	}
	return n, nil
}

// fill sets the domain of each network, read from its project in one statement.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, items []network.Network) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, n := range items {
		ids[i] = n.ProjectID.UUID()
	}
	rows, err := s.q.DomainsOfProjects(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, network.Type(), errcode.Search)
	}
	byProject := make(map[entity.ProjectID]entity.DomainID, len(rows))
	for _, r := range rows {
		byProject[r.ID] = r.DomainID
	}
	for i := range items {
		items[i].DomainID = byProject[items[i].ProjectID]
	}
	return nil
}
