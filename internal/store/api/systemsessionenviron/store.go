package systemsessionenvironstore

import (
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/systemsessionenviron/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
}

// Store runs the operations of the system session environ entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     systemSessionEnvironRows
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[systemsessionenviron.SystemSessionEnviron]
	orders   search.OrderMap[systemsessionenviron.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("system session environ store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("system session environ store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("system session environ store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("system session environ store: Graph is required")
	case d.History == nil:
		return nil, errors.New("system session environ store: History is required")
	case d.Positions == nil:
		return nil, errors.New("system session environ store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.SystemSessionEnviron,
		Entity:    systemsessionenviron.Type(),
		ID:        schema.SystemSessionEnvironID,
		CreatedAt: schema.SystemSessionEnvironCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.DomainKind{}.Type():  schema.SystemSessionEnvironScopeID,
			entity.ProjectKind{}.Type(): schema.SystemSessionEnvironScopeID,
		},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std: standard.Env{
			Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
			History:  d.History, Graph: d.Graph,
		},
		public:   d.Gate.PublicID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{public: d.Gate.PublicID().UUID}),
		orders: search.OrderMap[systemsessionenviron.OrderField]{
			systemsessionenviron.OrderKey:         search.Col(schema.SystemSessionEnvironKey),
			systemsessionenviron.OrderValueSource: search.Col(schema.SystemSessionEnvironValueSource),
			systemsessionenviron.OrderCreatedAt:   search.Col(schema.SystemSessionEnvironCreatedAt),
			systemsessionenviron.OrderUpdatedAt:   search.Col(schema.SystemSessionEnvironUpdatedAt),
		},
	}
	s.rows = systemSessionEnvironRows{s: s}
	return s, nil
}

// globalScope is the scope_type the database stores for the public scope.
const globalScope = "global"

// environRow is the columns of a system session environ as the statements of the store answer them.
type environRow struct {
	ID          entity.SystemSessionEnvironID
	Key         string
	ValueSource string
	ScopeType   string
	ScopeID     uuid.UUID
	State       string
	CreatedAt   pgtype.Timestamptz
	UpdatedAt   pgtype.Timestamptz
	DeletedAt   pgtype.Timestamptz
}

// environ is the entity of the row. A row is public when its scope type is global and its scope
// id is public.
func (r environRow) environ(public uuid.UUID) systemsessionenviron.SystemSessionEnviron {
	e := systemsessionenviron.SystemSessionEnviron{
		ID: r.ID, Key: r.Key, ValueSource: systemsessionenviron.ValueSource(r.ValueSource),
		State: lifecycle.State(r.State), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.ScopeType == globalScope && r.ScopeID == public {
		e.ScopeType = systemsessionenviron.ScopePublic
	} else {
		e.ScopeType = systemsessionenviron.ScopeType(r.ScopeType)
		id := r.ScopeID
		e.ScopeID = &id
	}
	if r.DeletedAt.Valid {
		t := r.DeletedAt.Time
		e.DeletedAt = &t
	}
	return e
}

func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SystemSessionEnvironID, schema.SystemSessionEnvironKey, schema.SystemSessionEnvironValueSource,
		schema.SystemSessionEnvironScopeType, schema.SystemSessionEnvironScopeID, schema.SystemSessionEnvironState,
		schema.SystemSessionEnvironCreatedAt, schema.SystemSessionEnvironUpdatedAt, schema.SystemSessionEnvironDeletedAt,
	}
}

// scanner reads a row of system_session_environ.
type scanner struct{ public uuid.UUID }

func (sc scanner) Scan(r search.Row) (systemsessionenviron.SystemSessionEnviron, error) {
	var x environRow
	if err := r.Scan(&x.ID, &x.Key, &x.ValueSource, &x.ScopeType, &x.ScopeID, &x.State, &x.CreatedAt, &x.UpdatedAt, &x.DeletedAt); err != nil {
		return systemsessionenviron.SystemSessionEnviron{}, err
	}
	return x.environ(sc.public), nil
}
