package rolepresetstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/rolepreset/internal/sqlgen"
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
	// Wakeup is passed to the standard operations; the role preset has no reconciler.
	Wakeup standard.Waker
}

// Store runs the operations of the role preset. Build it with New.
type Store struct {
	std      standard.Env
	rows     presetRows
	q        *sqlgen.Queries
	global   entity.RuntimeID
	public   entity.RuntimeID
	spec     *search.Spec
	searcher *search.Searcher[rolepreset.RolePreset]
	orders   search.OrderMap[rolepreset.OrderField]

	permSpec     *search.Spec
	permSearcher *search.Searcher[rolepreset.PermissionPreset]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("role preset store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("role preset store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("role preset store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("role preset store: Graph is required")
	case d.History == nil:
		return nil, errors.New("role preset store: History is required")
	case d.Positions == nil:
		return nil, errors.New("role preset store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("role preset store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.RolePresets,
		Entity:    rolepreset.Type(),
		ID:        schema.RolePresetsID,
		CreatedAt: schema.RolePresetsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	permSpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.RolePermissionPresets,
		Entity: rolepreset.Type(),
		Key:    []schema.AnyCol{schema.RolePermissionPresetsID},
		Scopes: map[entity.Type]schema.AnyCol{rolepreset.Type(): schema.RolePermissionPresetsRolePresetID},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		q:        sqlgen.New(),
		global:   d.Gate.GlobalID(),
		public:   d.Gate.PublicID(),
		spec:     spec,
		searcher: search.New(spec, presetScanner{}),
		orders: search.OrderMap[rolepreset.OrderField]{
			rolepreset.OrderCreatedAt: search.Col(schema.RolePresetsCreatedAt),
			rolepreset.OrderUpdatedAt: search.Col(schema.RolePresetsUpdatedAt),
			rolepreset.OrderName:      search.Col(schema.RolePresetsName),
		},
		permSpec:     permSpec,
		permSearcher: search.New(permSpec, permScanner{}),
	}
	s.rows = presetRows{s: s}
	return s, nil
}

func toPreset(r sqlgen.GetRolePresetRow) rolepreset.RolePreset {
	out := rolepreset.RolePreset{
		ID: r.ID, Name: r.Name, ScopeType: entity.Type(r.ScopeType), AutoAssign: r.AutoAssign,
		AutoAssignToOwner: r.AutoAssignToOwner, State: lifecycle.State(r.State),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.RoleNameTemplate.Valid {
		t := r.RoleNameTemplate.String
		out.RoleNameTemplate = &t
	}
	if r.ScopeID.Valid {
		id := r.ScopeID.UUID
		out.ScopeID = &id
	}
	return out
}

func toPermissionPreset(r sqlgen.RolePermissionPreset) rolepreset.PermissionPreset {
	return rolepreset.PermissionPreset{
		ID: r.ID, RolePresetID: r.RolePresetID, EntityType: r.EntityType,
		Bit: rbacBit(r.Permission), CreatedAt: r.CreatedAt.Time,
	}
}

func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RolePresetsID, schema.RolePresetsName, schema.RolePresetsRoleNameTemplate, schema.RolePresetsScopeType,
		schema.RolePresetsScopeID, schema.RolePresetsAutoAssign, schema.RolePresetsAutoAssignToOwner,
		schema.RolePresetsState, schema.RolePresetsCreatedAt, schema.RolePresetsUpdatedAt,
	}
}

func permissionColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RolePermissionPresetsID, schema.RolePermissionPresetsRolePresetID, schema.RolePermissionPresetsEntityType,
		schema.RolePermissionPresetsPermission, schema.RolePermissionPresetsCreatedAt,
	}
}

type presetScanner struct{}

func (presetScanner) Scan(r search.Row) (rolepreset.RolePreset, error) {
	var out rolepreset.RolePreset
	var scopeType, state string
	if err := r.Scan(&out.ID, &out.Name, &out.RoleNameTemplate, &scopeType, &out.ScopeID, &out.AutoAssign,
		&out.AutoAssignToOwner, &state, &out.CreatedAt, &out.UpdatedAt); err != nil {
		return rolepreset.RolePreset{}, err
	}
	out.ScopeType, out.State = entity.Type(scopeType), lifecycle.State(state)
	return out, nil
}

type permScanner struct{}

func (permScanner) Scan(r search.Row) (rolepreset.PermissionPreset, error) {
	var out rolepreset.PermissionPreset
	var bit int16
	if err := r.Scan(&out.ID, &out.RolePresetID, &out.EntityType, &bit, &out.CreatedAt); err != nil {
		return rolepreset.PermissionPreset{}, err
	}
	out.Bit = rbacBit(bit)
	return out, nil
}
