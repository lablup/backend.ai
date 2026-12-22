package auditlogstore

import (
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/auditlog/internal/sqlgen"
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
	// Settle is the settle window of the cursor search: a record created within it before the
	// time of the call is left out, because the commit order of such records is not final.
	// Zero means DefaultSettle.
	Settle time.Duration
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Positions *writepos.Recorder
	// Audit records the entry of a successful export. A search records none.
	Audit   audit.Recorder
	Options Options
}

// Store runs the reads of audit_logs. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[auditlog.Record]
}

// New returns the Store. It builds the search spec and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("audit log store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("audit log store: Gate is required")
	case d.Positions == nil:
		return nil, errors.New("audit log store: Positions is required")
	case d.Audit == nil:
		return nil, errors.New("audit log store: Audit is required")
	case d.Options.Settle < 0:
		return nil, fmt.Errorf("audit log store: settle window must not be negative: %s", d.Options.Settle)
	}
	settle := d.Options.Settle
	if settle == 0 {
		settle = DefaultSettle
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.AuditLogs,
		Entity:    auditlog.Type(),
		ID:        schema.AuditLogsID,
		CreatedAt: schema.AuditLogsCreatedAt,
		Settle:    settle,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		// A search records no audit entry: the recorder is for an export.
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, recordScanner{}),
	}, nil
}
