package ingressaccesstokenstore

import (
	"errors"
	"time"

	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/globalsettings"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	// Now is the clock of the expiry. Nil is time.Now.
	Now func() time.Time
}

// Options are the values of the store. A zero value is the default of the domain.
type Options struct {
	// DefaultTokenLifetime is the lifetime of a token whose issue names no expiry. The longest
	// lifetime is a global value each issue reads.
	DefaultTokenLifetime time.Duration
}

// Store runs the operations of the access tokens. Build it with New.
type Store struct {
	env             pipeline.Env
	now             func() time.Time
	defaultLifetime time.Duration
	settings        *globalsettings.Reader
	q               *sqlgen.Queries
	spec            *search.Spec
	searcher        *search.Searcher[ingressfrontend.AccessToken]
	orders          search.OrderMap[ingressfrontend.TokenOrderField]
	filters         search.FilterSpec[ingressfrontend.TokenFilter]
}

// New returns the Store.
func New(d Deps, o Options) (*Store, error) {
	if o.DefaultTokenLifetime == 0 {
		o.DefaultTokenLifetime = ingressfrontend.DefaultTokenLifetime
	}
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("ingress access token store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("ingress access token store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("ingress access token store: Audit is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("ingress access token store: Positions is required")
	case o.DefaultTokenLifetime < 0:
		return nil, errors.New("ingress access token store: the default lifetime is negative")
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
		env:             d.Pipeline,
		now:             d.Now,
		defaultLifetime: o.DefaultTokenLifetime,
		settings:        globalsettings.New(),
		q:               sqlgen.New(),
		spec:            spec,
		searcher:        search.New(spec, scanner{}),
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
		schema.IngressAccessTokensID, schema.IngressAccessTokensIngressID, schema.IngressAccessTokensExpiresAt,
		schema.IngressAccessTokensUserID, schema.IngressAccessTokensCreatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (ingressfrontend.AccessToken, error) {
	var t ingressfrontend.AccessToken
	err := r.Scan(&t.ID, &t.IngressID, &t.ExpiresAt, &t.UserID, &t.CreatedAt)
	return t, err
}
