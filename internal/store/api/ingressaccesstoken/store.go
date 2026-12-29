package ingressaccesstokenstore

import (
	"errors"
	"time"

	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
	// Now is the clock of the expiry. Nil is time.Now.
	Now func() time.Time
}

// Options are the limits of the expiry of a token. A zero value is the default of the domain.
type Options struct {
	Lifetime ingressfrontend.TokenLifetime
}

// Store runs the operations of the access tokens. Build it with New.
type Store struct {
	env      pipeline.Env
	now      func() time.Time
	lifetime ingressfrontend.TokenLifetime
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[ingressfrontend.AccessToken]
	orders   search.OrderMap[ingressfrontend.TokenOrderField]
	filters  search.FilterSpec[ingressfrontend.TokenFilter]
}

// New returns the Store.
func New(d Deps, o Options) (*Store, error) {
	if o.Lifetime.Default == 0 {
		o.Lifetime.Default = ingressfrontend.DefaultTokenLifetime
	}
	if o.Lifetime.Max == 0 {
		o.Lifetime.Max = ingressfrontend.MaxTokenLifetime
	}
	switch {
	case d.Pools == nil:
		return nil, errors.New("ingress access token store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("ingress access token store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("ingress access token store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("ingress access token store: Positions is required")
	case o.Lifetime.Default < 0 || o.Lifetime.Default > o.Lifetime.Max:
		return nil, errors.New("ingress access token store: the default lifetime is not between 0 and the longest one")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.IngressAccessTokens, Entity: ingressfrontend.TokenType(),
		ID: schema.IngressAccessTokensID, CreatedAt: schema.IngressAccessTokensCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		now:      d.Now,
		lifetime: o.Lifetime,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[ingressfrontend.TokenOrderField]{
			ingressfrontend.TokenOrderCreatedAt: search.Col(schema.IngressAccessTokensCreatedAt),
			ingressfrontend.TokenOrderExpiresAt: search.NullableCol(schema.IngressAccessTokensExpiresAt),
		},
		filters: filterSpec(),
	}, nil
}

// columns are the columns scanner reads, in order. The token hash is not among them.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.IngressAccessTokensID, schema.IngressAccessTokensIngressFrontendID, schema.IngressAccessTokensExpiresAt,
		schema.IngressAccessTokensUserID, schema.IngressAccessTokensDeploymentGroupID, schema.IngressAccessTokensCreatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (ingressfrontend.AccessToken, error) {
	var t ingressfrontend.AccessToken
	err := r.Scan(&t.ID, &t.FrontendID, &t.ExpiresAt, &t.UserID, &t.DeploymentGroupID, &t.CreatedAt)
	return t, err
}
