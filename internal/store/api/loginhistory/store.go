package loginhistorystore

import (
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/store/api/loginhistory/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// DefaultSettle is the settle window of a store whose Options give none.
const DefaultSettle = 5 * time.Second

// Options are the tunable values of the store.
type Options struct {
	// Settle is the settle window of the cursor search: a row created within it before the
	// time of the call is left out, because the commit order of such rows is not final.
	// Zero means DefaultSettle.
	Settle time.Duration
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Positions *writepos.Recorder
	Options   Options
}

// Store runs the reads of login_history. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[loginhistory.LoginHistory]
	orders   search.OrderMap[loginhistory.OrderField]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("login history store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("login history store: Gate is required")
	case d.Positions == nil:
		return nil, errors.New("login history store: Positions is required")
	case d.Options.Settle < 0:
		return nil, fmt.Errorf("login history store: settle window must not be negative: %s", d.Options.Settle)
	}
	settle := d.Options.Settle
	if settle == 0 {
		settle = DefaultSettle
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.LoginHistory,
		Entity:    loginhistory.Type(),
		ID:        schema.LoginHistoryID,
		CreatedAt: schema.LoginHistoryCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.LoginHistoryUserID},
		Settle:    settle,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		// A read records no audit entry, so the env has no recorder.
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders:   search.OrderMap[loginhistory.OrderField]{loginhistory.OrderCreatedAt: search.Col(schema.LoginHistoryCreatedAt)},
	}, nil
}

// columns are the columns scanner reads, in order.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.LoginHistoryID, schema.LoginHistoryUserID, schema.LoginHistoryDomainID, schema.LoginHistoryResult,
		schema.LoginHistoryFailReason, schema.LoginHistoryClientIP, schema.LoginHistoryCreatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (loginhistory.LoginHistory, error) {
	var h loginhistory.LoginHistory
	var id uuid.UUID
	var result string
	var ip *netip.Addr
	if err := r.Scan(&id, &h.UserID, &h.DomainID, &result, &h.FailReason, &ip, &h.CreatedAt); err != nil {
		return loginhistory.LoginHistory{}, err
	}
	h.ID, h.Result = entity.NewFieldID[entity.LoginHistoryKind](id), loginhistory.Result(result)
	if ip != nil {
		s := ip.String()
		h.ClientIP = &s
	}
	return h, nil
}
