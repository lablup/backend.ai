package vfolderstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolder/internal/sqlgen"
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

// Store runs the operations of the vfolder entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     vfolderRows
	reader   *rbacstore.Reader
	gate     *rbacstore.Gate
	graph    *graph.Writer
	history  *history.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[vfolder.VFolder]
	orders   search.OrderMap[vfolder.OrderField]

	sessionSpec     *search.Spec
	sessionSearcher *search.Searcher[session.Session]
	sessionOrders   search.OrderMap[session.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("vfolder store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("vfolder store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("vfolder store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("vfolder store: Graph is required")
	case d.History == nil:
		return nil, errors.New("vfolder store: History is required")
	case d.Positions == nil:
		return nil, errors.New("vfolder store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("vfolder store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Vfolders,
		Entity:    vfolder.Type(),
		ID:        schema.VfoldersID,
		CreatedAt: schema.VfoldersCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.ProjectKind{}.Type(): schema.VfoldersProjectID},
	})
	if err != nil {
		return nil, err
	}
	sessionSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Sessions,
		Entity:    session.Type(),
		ID:        schema.SessionsID,
		CreatedAt: schema.SessionsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		sessionSpec:     sessionSpec,
		sessionSearcher: search.New(sessionSpec, sessionScanner{}),
		sessionOrders:   sessionOrderMap(),
		std:             standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		reader:          rbacstore.NewReader(),
		gate:            d.Gate,
		graph:           d.Graph,
		history:         d.History,
		q:               sqlgen.New(),
		spec:            spec,
		searcher:        search.New(spec, vfolderScanner{}),
		orders: search.OrderMap[vfolder.OrderField]{
			vfolder.OrderName:      search.Col(schema.VfoldersName),
			vfolder.OrderUsageMode: search.Col(schema.VfoldersUsageMode),
			vfolder.OrderState:     search.Col(schema.VfoldersState),
			vfolder.OrderCreatedAt: search.Col(schema.VfoldersCreatedAt),
			vfolder.OrderUpdatedAt: search.Col(schema.VfoldersUpdatedAt),
			vfolder.OrderDeletedAt: search.NullableCol(schema.VfoldersDeletedAt),
		},
	}
	s.rows = vfolderRows{s: s}
	return s, nil
}

// toVFolder converts a row of a query. The row types of the queries have the same fields.
func toVFolder(r sqlgen.GetVFolderRow) vfolder.VFolder {
	v := vfolder.VFolder{
		ID:                     r.ID,
		Name:                   r.Name,
		UsageMode:              vfolder.UsageMode(r.UsageMode),
		Cloneable:              r.Cloneable,
		DefaultMountPermission: vfolder.MountPermission(r.DefaultMountPermission),
		ProjectID:              r.ProjectID,
		CreatorID:              r.CreatorID,
		StorageVolumeID:        r.StorageVolumeID,
		QuotaScopeID:           r.QuotaScopeID,
		SourceVFolderID:        r.SourceVfolderID,
		State:                  lifecycle.State(r.State),
		DesiredState:           lifecycle.DesiredState(r.DesiredState),
		CreatedAt:              r.CreatedAt.Time,
		UpdatedAt:              r.UpdatedAt.Time,
		MountPermission:        vfolder.MountNone,
	}
	if r.UnmanagedPath.Valid {
		p := r.UnmanagedPath.String
		v.UnmanagedPath = &p
	}
	if r.ForceRequestedAt.Valid {
		t := r.ForceRequestedAt.Time
		v.ForceRequestedAt = &t
	}
	if r.DeletedAt.Valid {
		t := r.DeletedAt.Time
		v.DeletedAt = &t
	}
	return v
}

// searchColumns are the columns vfolderScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.VfoldersID, schema.VfoldersName, schema.VfoldersProjectID, schema.VfoldersStorageVolumeID,
		schema.VfoldersUnmanagedPath, schema.VfoldersQuotaScopeID, schema.VfoldersUsageMode,
		schema.VfoldersDefaultMountPermission, schema.VfoldersCloneable, schema.VfoldersCreatorID,
		schema.VfoldersSourceVfolderID, schema.VfoldersState, schema.VfoldersDesiredState,
		schema.VfoldersForceRequestedAt, schema.VfoldersDeletedAt, schema.VfoldersCreatedAt, schema.VfoldersUpdatedAt,
	}
}

// vfolderScanner reads a row of vfolders.
type vfolderScanner struct{}

func (vfolderScanner) Scan(r search.Row) (vfolder.VFolder, error) {
	var v vfolder.VFolder
	var usage, perm, state string
	var desired *string
	if err := r.Scan(&v.ID, &v.Name, &v.ProjectID, &v.StorageVolumeID, &v.UnmanagedPath, &v.QuotaScopeID,
		&usage, &perm, &v.Cloneable, &v.CreatorID, &v.SourceVFolderID, &state, &desired,
		&v.ForceRequestedAt, &v.DeletedAt, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return vfolder.VFolder{}, err
	}
	v.UsageMode, v.DefaultMountPermission, v.State = vfolder.UsageMode(usage), vfolder.MountPermission(perm), lifecycle.State(state)
	if desired != nil {
		v.DesiredState = lifecycle.DesiredState(*desired)
	}
	v.MountPermission = vfolder.MountNone
	return v, nil
}
