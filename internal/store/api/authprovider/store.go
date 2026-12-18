package authproviderstore

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/authprovider/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Switcher is the store of the enabled states of the entity extensions
// (internal/store/api/entityext).
type Switcher interface {
	// ListsAll tells whether the acting user sees every entity extension, the disabled ones too.
	ListsAll(ctx context.Context) (bool, error)
	Enable(ctx context.Context, kind entityext.Kind, name entityext.Name) (entityext.State, error)
	Disable(ctx context.Context, kind entityext.Kind, name entityext.Name) (entityext.State, error)
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
	// Kinds is the registry of the kinds of login method.
	Kinds authprovider.Kinds
	// Addresser gives the addresses an instance registers at the IdP. Nil gives none.
	Addresser authprovider.Addresser
	// Secrets encrypts the secret column.
	Secrets *secret.Pool
	// Switcher is the store of the enabled states of the entity extensions.
	Switcher Switcher
}

// Store runs the operations of the login method instance. Build it with New.
type Store struct {
	std       standard.Env
	rows      instanceRows
	graph     *graph.Writer
	global    entity.RuntimeID
	kinds     authprovider.Kinds
	addresser authprovider.Addresser
	secret    *secretcol.Column
	switcher  Switcher
	q         *sqlgen.Queries
	spec      *search.Spec
	searcher  *search.Searcher[authprovider.Instance]
	orders    search.OrderMap[authprovider.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("auth provider store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("auth provider store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("auth provider store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("auth provider store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("auth provider store: Positions is required")
	case d.Kinds == nil:
		return nil, errors.New("auth provider store: Kinds is required")
	case d.Switcher == nil:
		return nil, errors.New("auth provider store: Switcher is required")
	}
	col, err := secretcol.New(d.Secrets, schema.AuthProvidersSecret)
	if err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.AuthProviders,
		Entity:    authprovider.Type(),
		ID:        schema.AuthProvidersID,
		CreatedAt: schema.AuthProvidersCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	addresser := d.Addresser
	if addresser == nil {
		addresser = authprovider.NoAddresses{}
	}
	s := &Store{
		std:       standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:     d.Graph,
		global:    d.Gate.GlobalID(),
		kinds:     d.Kinds,
		addresser: addresser,
		secret:    col,
		switcher:  d.Switcher,
		q:         sqlgen.New(),
		spec:      spec,
		orders: search.OrderMap[authprovider.OrderField]{
			authprovider.OrderCreatedAt: search.Col(schema.AuthProvidersCreatedAt),
			authprovider.OrderUpdatedAt: search.Col(schema.AuthProvidersUpdatedAt),
			authprovider.OrderName:      search.Col(schema.AuthProvidersName),
			authprovider.OrderRank:      search.Col(schema.AuthProvidersRank),
		},
	}
	s.searcher = search.New(spec, instanceScanner{})
	s.rows = instanceRows{s: s}
	return s, nil
}

// instanceColumns are the columns instanceScanner reads, in order. The secret is not one of them.
func instanceColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.AuthProvidersID, schema.AuthProvidersSlug, schema.AuthProvidersKind, schema.AuthProvidersName,
		schema.AuthProvidersRank, schema.AuthProvidersEnabled, schema.AuthProvidersProvisioning,
		schema.AuthProvidersRequireApproval, schema.AuthProvidersRoleCap, schema.AuthProvidersRequireSecondFactor,
		schema.AuthProvidersAllowedAcrs, schema.AuthProvidersTrustEmail, schema.AuthProvidersEmailDomains,
		schema.AuthProvidersCreateDomainID, schema.AuthProvidersCreateRole, schema.AuthProvidersCreateResourcePolicyID,
		schema.AuthProvidersGroupClaim, schema.AuthProvidersSettings, schema.AuthProvidersCreatedAt, schema.AuthProvidersUpdatedAt,
	}
}

// instanceScanner reads a row of auth_providers. The secret fields, the group projects and the
// addresses are set by Fill.
type instanceScanner struct{}

func (instanceScanner) Scan(r search.Row) (authprovider.Instance, error) {
	var v authprovider.Instance
	var settings []byte
	if err := r.Scan(&v.ID, &v.Slug, &v.Kind, &v.Name, &v.Rank, &v.Enabled, &v.Provisioning, &v.RequireApproval,
		&v.RoleCap, &v.RequireSecondFactor, &v.AllowedACRs, &v.TrustEmail, &v.EmailDomains, &v.CreateDomainID,
		&v.CreateRole, &v.CreateResourcePolicyID, &v.GroupClaim, &settings, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return authprovider.Instance{}, err
	}
	s, err := entityext.NewSettings(settings)
	if err != nil {
		return authprovider.Instance{}, err
	}
	v.Settings = s
	v.SecretFields = []string{}
	v.GroupProjects = []authprovider.GroupProject{}
	return v, nil
}

// toInstance converts a row of a query. The secret fields, the group projects and the addresses
// are set by the caller.
func toInstance(r sqlgen.AuthProvider) authprovider.Instance {
	return authprovider.Instance{
		ID:                     r.ID,
		Slug:                   r.Slug,
		Kind:                   r.Kind,
		Name:                   r.Name,
		Rank:                   r.Rank,
		Enabled:                r.Enabled,
		Provisioning:           r.Provisioning,
		RequireApproval:        r.RequireApproval,
		RoleCap:                r.RoleCap,
		RequireSecondFactor:    r.RequireSecondFactor,
		AllowedACRs:            r.AllowedAcrs,
		TrustEmail:             r.TrustEmail,
		EmailDomains:           r.EmailDomains,
		CreateDomainID:         r.CreateDomainID,
		CreateRole:             textPtr(r.CreateRole),
		CreateResourcePolicyID: r.CreateResourcePolicyID,
		GroupClaim:             textPtr(r.GroupClaim),
		GroupProjects:          []authprovider.GroupProject{},
		Settings:               r.Settings,
		SecretFields:           []string{},
		CreatedAt:              timeOf(r.CreatedAt),
		UpdatedAt:              timeOf(r.UpdatedAt),
	}
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func text(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func timeOf(t pgtype.Timestamptz) time.Time { return t.Time }
