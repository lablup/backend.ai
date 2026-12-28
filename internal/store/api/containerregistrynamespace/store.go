package namespacestore

import (
	"errors"
	"fmt"
	"io"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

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
	// Random is the source of the webhook secret. Nil is crypto/rand.
	Random io.Reader
	// Secrets decrypts credentials.secret, for the login of a quota call.
	Secrets *secret.Pool
}

// Store runs the operations of the container registry namespace. Build it with New.
type Store struct {
	std      standard.Env
	rows     namespaceRows
	global   entity.RuntimeID
	public   publicLink
	graph    *graph.Writer
	history  *history.Writer
	q        *sqlgen.Queries
	random   io.Reader
	secrets  *secretcol.Column
	spec     *search.Spec
	searcher *search.Searcher[registrynamespace.Namespace]
	orders   search.OrderMap[registrynamespace.OrderField]

	projectSearcher *search.Searcher[registrynamespace.ProjectRelation]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("container registry namespace store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("container registry namespace store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("container registry namespace store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("container registry namespace store: Graph is required")
	case d.History == nil:
		return nil, errors.New("container registry namespace store: History is required")
	case d.Positions == nil:
		return nil, errors.New("container registry namespace store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("container registry namespace store: Wakeup is required")
	}
	secrets, err := secretcol.New(d.Secrets, schema.CredentialsSecret)
	if err != nil {
		return nil, fmt.Errorf("container registry namespace store: %w", err)
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ContainerRegistryNamespaces,
		Entity:    registrynamespace.Type(),
		ID:        schema.ContainerRegistryNamespacesID,
		CreatedAt: schema.ContainerRegistryNamespacesCreatedAt,
		ScopeLinks: map[entity.Type]search.ScopeLink{
			entity.DomainKind{}.Type(): {
				Key:   schema.DomainContainerRegistryRelationsNamespaceID,
				Scope: schema.DomainContainerRegistryRelationsDomainID,
			},
			entity.ProjectKind{}.Type(): {
				Key:   schema.ProjectContainerRegistryRelationsNamespaceID,
				Scope: schema.ProjectContainerRegistryRelationsProjectID,
			},
			entity.CredentialKind{}.Type(): {
				Key:   schema.ContainerRegistryCredentialNamespacesNamespaceID,
				Scope: schema.ContainerRegistryCredentialNamespacesCredentialID,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	projectSpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.ProjectContainerRegistryRelations,
		Entity: registrynamespace.ProjectType(),
		Key:    []schema.AnyCol{schema.ProjectContainerRegistryRelationsProjectID, schema.ProjectContainerRegistryRelationsNamespaceID},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	random := d.Random
	if random == nil {
		random = registrynamespace.RandomSource()
	}
	s := &Store{
		random:   random,
		secrets:  secrets,
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		global:   d.Gate.GlobalID(),
		public:   publicLink{graph: d.Graph, scope: d.Gate.PublicID()},
		graph:    d.Graph,
		history:  d.History,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, namespaceScanner{}),

		projectSearcher: search.New(projectSpec, projectScanner{}),
		orders: search.OrderMap[registrynamespace.OrderField]{
			registrynamespace.OrderCreatedAt: search.Col(schema.ContainerRegistryNamespacesCreatedAt),
			registrynamespace.OrderUpdatedAt: search.Col(schema.ContainerRegistryNamespacesUpdatedAt),
			registrynamespace.OrderNamespace: search.Col(schema.ContainerRegistryNamespacesNamespace),
			registrynamespace.OrderIsGlobal:  search.Col(schema.ContainerRegistryNamespacesIsGlobal),
		},
	}
	s.rows = namespaceRows{s: s}
	return s, nil
}

// namespaceColumns are the columns namespaceScanner reads, in order.
func namespaceColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ContainerRegistryNamespacesID, schema.ContainerRegistryNamespacesRegistryID,
		schema.ContainerRegistryNamespacesNamespace, schema.ContainerRegistryNamespacesSettings,
		schema.ContainerRegistryNamespacesWebhookSecretHash, schema.ContainerRegistryNamespacesIsGlobal,
		schema.ContainerRegistryNamespacesDesiredState, schema.ContainerRegistryNamespacesState,
		schema.ContainerRegistryNamespacesCreatedAt, schema.ContainerRegistryNamespacesUpdatedAt,
	}
}

// namespaceScanner reads a row of container_registry_namespaces.
type namespaceScanner struct{}

func (namespaceScanner) Scan(r search.Row) (registrynamespace.Namespace, error) {
	var v registrynamespace.Namespace
	var settings, secretHash []byte
	var desired *string
	var state string
	if err := r.Scan(&v.ID, &v.RegistryID, &v.Namespace, &settings, &secretHash, &v.IsGlobal, &desired, &state, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return registrynamespace.Namespace{}, err
	}
	s, err := entityext.NewSettings(settings)
	if err != nil {
		return registrynamespace.Namespace{}, err
	}
	v.Settings = s
	v.HasWebhookSecret = secretHash != nil
	if desired != nil {
		v.DesiredState = lifecycle.DesiredState(*desired)
	}
	v.State = lifecycle.State(state)
	return v, nil
}

// toNamespace converts a row of a query. The row types of the queries have the same fields.
func toNamespace(r sqlgen.GetContainerRegistryNamespaceRow) (registrynamespace.Namespace, error) {
	s, err := entityext.NewSettings(r.Settings)
	if err != nil {
		return registrynamespace.Namespace{}, err
	}
	return registrynamespace.Namespace{
		ID:               r.ID,
		RegistryID:       r.RegistryID,
		Namespace:        r.Namespace,
		Settings:         s,
		HasWebhookSecret: r.HasWebhookSecret,
		IsGlobal:         r.IsGlobal,
		DesiredState:     lifecycle.DesiredState(r.DesiredState.String),
		State:            lifecycle.State(r.State),
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}, nil
}
