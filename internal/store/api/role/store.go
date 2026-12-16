package rolestore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/role/internal/sqlgen"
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
	// Pools is the primary pool, which every write uses, and the standby pool a read
	// declared ReadStandby may use.
	Pools   *db.Pools
	Gate    *rbacstore.Gate
	Audit   audit.Recorder
	Graph   *graph.Writer
	History *history.Writer
	// Positions records the write positions after the commit of a write.
	Positions *writepos.Recorder
	// Wakeup is passed to the standard operations; the role has no reconciler.
	Wakeup standard.Waker
}

// Store runs the operations of the role entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     roleRows
	graph    *graph.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[role.Role]
	orders   search.OrderMap[role.OrderField]

	userSpec     *search.Spec
	userSearcher *search.Searcher[role.RoleUser]
	userOrders   search.OrderMap[role.UserOrderField]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("role store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("role store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("role store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("role store: Graph is required")
	case d.History == nil:
		return nil, errors.New("role store: History is required")
	case d.Positions == nil:
		return nil, errors.New("role store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("role store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Roles,
		Entity:    role.Type(),
		ID:        schema.RolesID,
		CreatedAt: schema.RolesCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.DomainKind{}.Type():  schema.RolesScopeID,
			entity.ProjectKind{}.Type(): schema.RolesScopeID,
			entity.UserKind{}.Type():    schema.RolesScopeID,
		},
	})
	if err != nil {
		return nil, err
	}
	userSpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.RoleUserRelations,
		Entity: role.Type(),
		Key:    []schema.AnyCol{schema.RoleUserRelationsUserID, schema.RoleUserRelationsRoleID},
		Scopes: map[entity.Type]schema.AnyCol{
			entity.RoleKind{}.Type(): schema.RoleUserRelationsRoleID,
			entity.UserKind{}.Type(): schema.RoleUserRelationsUserID,
		},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		graph:    d.Graph,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, roleScanner{}),
		orders: search.OrderMap[role.OrderField]{
			role.OrderCreatedAt: search.Col(schema.RolesCreatedAt),
			role.OrderUpdatedAt: search.Col(schema.RolesUpdatedAt),
			role.OrderName:      search.Col(schema.RolesName),
		},
		userSpec:     userSpec,
		userSearcher: search.New(userSpec, userScanner{}),
		userOrders: search.OrderMap[role.UserOrderField]{
			role.OrderGrantedAt: search.Col(schema.RoleUserRelationsGrantedAt),
		},
	}
	s.rows = roleRows{s: s}
	return s, nil
}

// toRole converts a row of a query. The row types of the queries have the same fields.
func toRole(r sqlgen.GetRoleRow) role.Role {
	out := role.Role{
		ID:           r.ID,
		Name:         r.Name,
		Source:       role.Source(r.Source),
		State:        lifecycle.State(r.State),
		AutoAssign:   r.AutoAssign,
		ScopeType:    entity.Type(r.ScopeType),
		ScopeID:      r.ScopeID,
		RolePresetID: r.RolePresetID,
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}
	if r.Description.Valid {
		d := r.Description.String
		out.Description = &d
	}
	return out
}

// searchColumns are the columns roleScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RolesID, schema.RolesName, schema.RolesDescription, schema.RolesSource, schema.RolesState,
		schema.RolesAutoAssign, schema.RolesScopeType, schema.RolesScopeID, schema.RolesRolePresetID,
		schema.RolesCreatedAt, schema.RolesUpdatedAt,
	}
}

// roleScanner reads a row of roles.
type roleScanner struct{}

func (roleScanner) Scan(r search.Row) (role.Role, error) {
	var out role.Role
	var source, state, scopeType string
	if err := r.Scan(&out.ID, &out.Name, &out.Description, &source, &state, &out.AutoAssign,
		&scopeType, &out.ScopeID, &out.RolePresetID, &out.CreatedAt, &out.UpdatedAt); err != nil {
		return role.Role{}, err
	}
	out.Source, out.State, out.ScopeType = role.Source(source), lifecycle.State(state), entity.Type(scopeType)
	return out, nil
}
