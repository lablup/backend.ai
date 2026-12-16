package credentialstore

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/credential/internal/sqlgen"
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
	// Secrets encrypts and decrypts credentials.secret.
	Secrets *secret.Pool
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the credential. Build it with New.
type Store struct {
	std      standard.Env
	rows     credentialRows
	global   entity.RuntimeID
	graph    *graph.Writer
	history  *history.Writer
	secrets  *secretcol.Column
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[storedRow]
	// namespaces reads the ids of the namespaces a namespace condition of a search names.
	namespaces *search.Searcher[entity.ContainerRegistryNamespaceID]
	orders     search.OrderMap[credential.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("credential store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("credential store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("credential store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("credential store: Graph is required")
	case d.History == nil:
		return nil, errors.New("credential store: History is required")
	case d.Positions == nil:
		return nil, errors.New("credential store: Positions is required")
	case d.Secrets == nil:
		return nil, errors.New("credential store: Secrets is required")
	case d.Wakeup == nil:
		return nil, errors.New("credential store: Wakeup is required")
	}
	col, err := secretcol.New(d.Secrets, schema.CredentialsSecret)
	if err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Credentials,
		Entity:    credential.Type(),
		ID:        schema.CredentialsID,
		CreatedAt: schema.CredentialsCreatedAt,
		ScopeLinks: map[entity.Type]search.ScopeLink{
			entity.ContainerRegistryKind{}.Type(): {
				Key:   schema.ContainerRegistryCredentialsCredentialID,
				Scope: schema.ContainerRegistryCredentialsRegistryID,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	nsSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ContainerRegistryNamespaces,
		Entity:    registrynamespace.Type(),
		ID:        schema.ContainerRegistryNamespacesID,
		CreatedAt: schema.ContainerRegistryNamespacesCreatedAt,
		MaxLimit:  maxNamespaces + 1,
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:        standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		global:     d.Gate.GlobalID(),
		graph:      d.Graph,
		history:    d.History,
		secrets:    col,
		q:          sqlgen.New(),
		spec:       spec,
		searcher:   search.New(spec, storedScanner{}),
		namespaces: search.New(nsSpec, namespaceScanner{}),
		orders: search.OrderMap[credential.OrderField]{
			credential.OrderCreatedAt: search.Col(schema.CredentialsCreatedAt),
			credential.OrderUpdatedAt: search.Col(schema.CredentialsUpdatedAt),
			credential.OrderName:      search.Col(schema.CredentialsName),
			credential.OrderType:      search.Col(schema.CredentialsType),
		},
	}
	s.rows = credentialRows{s: s}
	return s, nil
}

// storedRow is a row of credentials as the search reads it: the credential with the stored
// secret, which fill turns into the names of its fields.
type storedRow struct {
	credential credential.Credential
	secret     string
}

// credentialColumns are the columns storedScanner reads, in order.
func credentialColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.CredentialsID, schema.CredentialsName, schema.CredentialsType, schema.CredentialsSettings,
		schema.CredentialsSecret, schema.CredentialsDesiredState, schema.CredentialsState,
		schema.CredentialsCreatedAt, schema.CredentialsUpdatedAt,
	}
}

// storedScanner reads a row of credentials.
type storedScanner struct{}

func (storedScanner) Scan(r search.Row) (storedRow, error) {
	var v storedRow
	var settings []byte
	var desired *string
	var state string
	c := &v.credential
	if err := r.Scan(&c.ID, &c.Name, &c.Type, &settings, &v.secret, &desired, &state, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return storedRow{}, err
	}
	s, err := entityext.NewSettings(settings)
	if err != nil {
		return storedRow{}, err
	}
	c.Settings = s
	if desired != nil {
		c.DesiredState = lifecycle.DesiredState(*desired)
	}
	c.State = lifecycle.State(state)
	return v, nil
}

// credentialOf converts a row of a query: the fields the secret holds are named by decrypting
// it, and the server comes from registry when the credential serves one.
func (s *Store) credentialOf(ctx context.Context, r sqlgen.Credential, registry *entity.ContainerRegistryID) (credential.Credential, error) {
	settings, err := entityext.NewSettings(r.Settings)
	if err != nil {
		return credential.Credential{}, err
	}
	v := credential.Credential{
		ID: r.ID, Name: r.Name, Type: r.Type, Settings: settings, RegistryID: registry,
		DesiredState: lifecycle.DesiredState(r.DesiredState.String), State: lifecycle.State(r.State),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if v.SecretFields, err = s.secretFields(ctx, r.Type, r.Secret); err != nil {
		return credential.Credential{}, err
	}
	return v, nil
}

// secretFields names the fields the stored secret holds, in the order of the kind.
func (s *Store) secretFields(ctx context.Context, kindName, stored string) ([]string, error) {
	kind, ok, err := credential.KindOf(kindName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []string{}, nil
	}
	plain, err := s.secrets.Decrypt(ctx, stored)
	if err != nil {
		return nil, err
	}
	return kind.StoredFields(json.RawMessage(plain))
}
