package historystore

import (
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/store/postgres"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// DefaultSettle is the settle window of a store whose Options give none.
const DefaultSettle = 5 * time.Second

// Options are the tunable values of the store.
type Options struct {
	// Settle is the settle window of the cursor search: a record created within it before the
	// time of the call is left out, because the commit order of such records is not final.
	// It has to exceed the longest transaction that writes a record. Zero means DefaultSettle.
	Settle time.Duration
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool and the standby pool a read declared ReadStandbyPermissionOnly
	// may use.
	Pools     *postgres.Pools
	Gate      *rbacstore.Gate
	Positions *writepos.Recorder
	Options   Options
}

// Store runs the searches of transition_history that the API server uses. Build it with New.
type Store struct {
	env      operate.Env
	spec     *search.Spec
	searcher *search.Searcher[history.Record]
}

// New returns the Store. It builds the search spec and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("history store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("history store: Gate is required")
	case d.Positions == nil:
		return nil, errors.New("history store: Positions is required")
	case d.Options.Settle < 0:
		return nil, fmt.Errorf("history store: settle window must not be negative: %s", d.Options.Settle)
	}
	settle := d.Options.Settle
	if settle == 0 {
		settle = DefaultSettle
	}
	spec, err := search.NewSpec(schema.TransitionHistory,
		search.WithEntity(history.TypeOfRecord()),
		search.WithID(schema.TransitionHistoryID),
		search.WithCreatedAt(schema.TransitionHistoryCreatedAt),
		search.WithSettle(settle),
	)
	if err != nil {
		return nil, err
	}
	return &Store{
		// A read records no audit entry, so the env has no recorder.
		env:      operate.Env{Pools: d.Pools, Gate: d.Gate, Positions: d.Positions},
		spec:     spec,
		searcher: search.New(spec, scanRecord),
	}, nil
}
