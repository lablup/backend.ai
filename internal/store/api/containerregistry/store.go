package registrystore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistry/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// settingsColumn is the `settings` column as the search of the query keys names it.
const settingsColumn schema.Col[entityext.Settings] = "container_registries.settings"

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the container registry server. Build it with New.
type Store struct {
	std      standard.Env
	rows     registryRows
	global   entity.RuntimeID
	graph    *graph.Writer
	history  *history.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[containerregistry.Registry]
	orders   search.OrderMap[containerregistry.OrderField]
	// queryKeys are the settings keys a search takes an equality condition on.
	queryKeys *containerregistry.QueryRegistry
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("container registry store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("container registry store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("container registry store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("container registry store: Graph is required")
	case d.History == nil:
		return nil, errors.New("container registry store: History is required")
	case d.Positions == nil:
		return nil, errors.New("container registry store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("container registry store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ContainerRegistries,
		Entity:    containerregistry.Type(),
		ID:        schema.ContainerRegistriesID,
		CreatedAt: schema.ContainerRegistriesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	queryKeys, err := containerregistry.NewQueryRegistry()
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		queryKeys: queryKeys,
		std:       standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		global:    d.Gate.GlobalID(),
		graph:     d.Graph,
		history:   d.History,
		q:         sqlgen.New(),
		spec:      spec,
		searcher:  search.New(spec, registryScanner{}),
		orders: search.OrderMap[containerregistry.OrderField]{
			containerregistry.OrderCreatedAt:    search.Col(schema.ContainerRegistriesCreatedAt),
			containerregistry.OrderUpdatedAt:    search.Col(schema.ContainerRegistriesUpdatedAt),
			containerregistry.OrderRegistryName: search.Col(schema.ContainerRegistriesRegistryName),
			containerregistry.OrderURL:          search.Col(schema.ContainerRegistriesURL),
			containerregistry.OrderType:         search.Col(schema.ContainerRegistriesType),
		},
	}
	s.rows = registryRows{s: s}
	return s, nil
}

// registryColumns are the columns registryScanner reads, in order.
func registryColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ContainerRegistriesID, schema.ContainerRegistriesRegistryName, schema.ContainerRegistriesURL,
		schema.ContainerRegistriesSslVerify, schema.ContainerRegistriesType, schema.ContainerRegistriesSettings,
		schema.ContainerRegistriesDesiredState, schema.ContainerRegistriesState,
		schema.ContainerRegistriesCreatedAt, schema.ContainerRegistriesUpdatedAt,
	}
}

// registryScanner reads a row of container_registries.
type registryScanner struct{}

func (registryScanner) Scan(r search.Row) (containerregistry.Registry, error) {
	var v containerregistry.Registry
	var settings []byte
	var desired *string
	var state string
	if err := r.Scan(&v.ID, &v.RegistryName, &v.URL, &v.SslVerify, &v.Type, &settings, &desired, &state, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return containerregistry.Registry{}, err
	}
	s, err := entityext.NewSettings(settings)
	if err != nil {
		return containerregistry.Registry{}, err
	}
	v.Settings = s
	if desired != nil {
		v.DesiredState = lifecycle.DesiredState(*desired)
	}
	v.State = lifecycle.State(state)
	return v, nil
}

// toRegistry converts a row of a query. The row types of the queries have the same fields.
func toRegistry(r sqlgen.GetContainerRegistryRow) (containerregistry.Registry, error) {
	s, err := entityext.NewSettings(r.Settings)
	if err != nil {
		return containerregistry.Registry{}, err
	}
	return containerregistry.Registry{
		ID:           r.ID,
		RegistryName: r.RegistryName,
		URL:          r.Url,
		SslVerify:    r.SslVerify,
		Type:         r.Type,
		Settings:     s,
		DesiredState: lifecycle.DesiredState(r.DesiredState.String),
		State:        lifecycle.State(r.State),
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}, nil
}
