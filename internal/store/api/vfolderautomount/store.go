package vfolderautomountstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolderautomount/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool, which every write uses, and the standby pool a read
	// declared ReadStandby may use.
	Pools   *db.Pools
	Gate    *rbacstore.Gate
	Audit   audit.Recorder
	Graph   *graph.Writer
	History *history.Writer
	// Positions records the write positions after the commit of a write.
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the vfolder auto mount entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     autoMountRows
	graph    *graph.Writer
	history  *history.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[vfolderautomount.AutoMount]
	orders   search.OrderMap[vfolderautomount.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("vfolder auto mount store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("vfolder auto mount store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("vfolder auto mount store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("vfolder auto mount store: Graph is required")
	case d.History == nil:
		return nil, errors.New("vfolder auto mount store: History is required")
	case d.Positions == nil:
		return nil, errors.New("vfolder auto mount store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("vfolder auto mount store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.VfolderAutoMounts,
		Entity:    vfolderautomount.Type(),
		ID:        schema.VfolderAutoMountsID,
		CreatedAt: schema.VfolderAutoMountsCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.ProjectKind{}.Type(): schema.VfolderAutoMountsProjectID,
			entity.UserKind{}.Type():    schema.VfolderAutoMountsUserID,
			entity.VFolderKind{}.Type(): schema.VfolderAutoMountsVfolderID,
		},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		graph:    d.Graph,
		history:  d.History,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, autoMountScanner{}),
		orders: search.OrderMap[vfolderautomount.OrderField]{
			vfolderautomount.OrderCreatedAt:        search.Col(schema.VfolderAutoMountsCreatedAt),
			vfolderautomount.OrderUpdatedAt:        search.Col(schema.VfolderAutoMountsUpdatedAt),
			vfolderautomount.OrderDeletedAt:        search.NullableCol(schema.VfolderAutoMountsDeletedAt),
			vfolderautomount.OrderMountDestination: search.Col(schema.VfolderAutoMountsMountDestination),
		},
	}
	s.rows = autoMountRows{s: s}
	return s, nil
}

// toAutoMount converts a row of a query. The row types of the queries have the same fields.
func toAutoMount(r sqlgen.GetVFolderAutoMountRow) vfolderautomount.AutoMount {
	m := vfolderautomount.AutoMount{
		ID:               r.ID,
		ProjectID:        r.ProjectID,
		UserID:           r.UserID,
		VFolderID:        r.VfolderID,
		MountDestination: r.MountDestination,
		Subpath:          r.Subpath,
		MountPermission:  vfolderautomount.MountPermission(r.MountPermission),
		State:            lifecycle.State(r.State),
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}
	if r.DeletedAt.Valid {
		t := r.DeletedAt.Time
		m.DeletedAt = &t
	}
	return m
}

// searchColumns are the columns autoMountScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.VfolderAutoMountsID, schema.VfolderAutoMountsProjectID, schema.VfolderAutoMountsUserID,
		schema.VfolderAutoMountsVfolderID, schema.VfolderAutoMountsMountDestination, schema.VfolderAutoMountsSubpath,
		schema.VfolderAutoMountsMountPermission, schema.VfolderAutoMountsState, schema.VfolderAutoMountsCreatedAt,
		schema.VfolderAutoMountsUpdatedAt, schema.VfolderAutoMountsDeletedAt,
	}
}

// autoMountScanner reads a row of vfolder_auto_mounts.
type autoMountScanner struct{}

func (autoMountScanner) Scan(r search.Row) (vfolderautomount.AutoMount, error) {
	var m vfolderautomount.AutoMount
	var permission, state string
	if err := r.Scan(&m.ID, &m.ProjectID, &m.UserID, &m.VFolderID, &m.MountDestination, &m.Subpath,
		&permission, &state, &m.CreatedAt, &m.UpdatedAt, &m.DeletedAt); err != nil {
		return vfolderautomount.AutoMount{}, err
	}
	m.MountPermission, m.State = vfolderautomount.MountPermission(permission), lifecycle.State(state)
	return m, nil
}
