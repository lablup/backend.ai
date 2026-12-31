package ingressfrontendstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/ingressfrontend/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a write that leaves a frontend pending.
	Wakeup standard.Waker
}

// Store reads and writes the ingress frontends. Build it with New.
type Store struct {
	env      pipeline.Env
	claim    *ingressclaim.Writer
	history  *history.Writer
	wakeup   standard.Waker
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[ingressfrontendid.FrontendID]
	orders   search.OrderMap[ingressfrontend.OrderField]
	filters  search.FilterSpec[ingressfrontend.Filter]

	ingressSpec     *search.Spec
	ingressSearcher *search.Searcher[ingress.IngressID]
	ingressOrders   search.OrderMap[ingressfrontend.IngressOrderField]
	ingressFilters  search.FilterSpec[ingressfrontend.IngressFilter]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("ingress frontend store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("ingress frontend store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("ingress frontend store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("ingress frontend store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("ingress frontend store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.IngressFrontends, Entity: ingressfrontendid.Kind{}.FieldType(),
		ID: schema.IngressFrontendsID, CreatedAt: schema.IngressFrontendsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	ingressSpec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Ingresses, Entity: ingress.Kind{}.Type(),
		ID: schema.IngressesID, CreatedAt: schema.IngressesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	return &Store{
		claim:    claim,
		history:  history.New(),
		wakeup:   d.Wakeup,
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, idScanner{}),
		orders: search.OrderMap[ingressfrontend.OrderField]{
			ingressfrontend.OrderCreatedAt: search.Col(schema.IngressFrontendsCreatedAt),
			ingressfrontend.OrderSubdomain: search.Col(schema.IngressFrontendsSubdomain),
			ingressfrontend.OrderPort:      search.Col(schema.IngressFrontendsPort),
			ingressfrontend.OrderState:     search.Col(schema.IngressFrontendsState),
		},
		filters: filterSpec(),

		ingressSpec:     ingressSpec,
		ingressSearcher: search.New(ingressSpec, ingressIDScanner{}),
		ingressOrders: search.OrderMap[ingressfrontend.IngressOrderField]{
			ingressfrontend.IngressOrderCreatedAt: search.Col(schema.IngressesCreatedAt),
		},
		ingressFilters: ingressFilterSpec(),
	}, nil
}

// idScanner reads the id of a frontend. The rows are read by id afterwards.
type idScanner struct{}

func (idScanner) Scan(r search.Row) (ingressfrontendid.FrontendID, error) {
	var id ingressfrontendid.FrontendID
	err := r.Scan(&id)
	return id, err
}
