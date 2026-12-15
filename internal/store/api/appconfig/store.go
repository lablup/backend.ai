package appconfigstore

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/appconfig/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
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
	Wakeup    standard.Waker
}

// DefinitionStore runs the operations of the app config definition. Build it with New.
type DefinitionStore struct {
	std      standard.Env
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[appconfig.Definition]
	orders   search.OrderMap[appconfig.DefinitionOrderField]
	rows     definitionRows
}

// New returns the DefinitionStore.
func New(d Deps) (*DefinitionStore, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.AppConfigDefinitions,
		Entity:    appconfig.DefinitionType(),
		ID:        schema.AppConfigDefinitionsID,
		CreatedAt: schema.AppConfigDefinitionsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &DefinitionStore{
		std:      d.standardEnv(),
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, definitionScanner{}),
		orders: search.OrderMap[appconfig.DefinitionOrderField]{
			appconfig.DefinitionOrderCreatedAt: search.Col(schema.AppConfigDefinitionsCreatedAt),
			appconfig.DefinitionOrderName:      search.Col(schema.AppConfigDefinitionsName),
		},
	}
	s.rows = definitionRows{s: s}
	return s, nil
}

func (d Deps) check() error {
	switch {
	case d.Pools == nil:
		return errors.New("app config store: Pools is required")
	case d.Gate == nil:
		return errors.New("app config store: Gate is required")
	case d.Audit == nil:
		return errors.New("app config store: Audit is required")
	case d.Graph == nil:
		return errors.New("app config store: Graph is required")
	case d.History == nil:
		return errors.New("app config store: History is required")
	case d.Positions == nil:
		return errors.New("app config store: Positions is required")
	case d.Wakeup == nil:
		return errors.New("app config store: Wakeup is required")
	}
	return nil
}

func (d Deps) standardEnv() standard.Env {
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	return standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph}
}

func toDefinition(id entity.AppConfigDefinitionID, name string, created, updated pgtype.Timestamptz) appconfig.Definition {
	return appconfig.Definition{ID: id, Name: name, CreatedAt: created.Time, UpdatedAt: updated.Time}
}

func definitionColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.AppConfigDefinitionsID, schema.AppConfigDefinitionsName,
		schema.AppConfigDefinitionsCreatedAt, schema.AppConfigDefinitionsUpdatedAt,
	}
}

type definitionScanner struct{}

func (definitionScanner) Scan(r search.Row) (appconfig.Definition, error) {
	var d appconfig.Definition
	var created, updated time.Time
	if err := r.Scan(&d.ID, &d.Name, &created, &updated); err != nil {
		return appconfig.Definition{}, err
	}
	d.CreatedAt, d.UpdatedAt = created, updated
	return d, nil
}
