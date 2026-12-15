package resourcegroupstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcegroup/internal/sqlgen"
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
	// Wakeup is passed to the standard operations; the resource group has no reconciler.
	Wakeup standard.Waker
}

// Store runs the operations of the resource group entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     resourceGroupRows
	global   entity.RuntimeID
	graph    *graph.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[resourcegroup.ResourceGroup]
	orders   search.OrderMap[resourcegroup.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("resource group store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("resource group store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("resource group store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("resource group store: Graph is required")
	case d.History == nil:
		return nil, errors.New("resource group store: History is required")
	case d.Positions == nil:
		return nil, errors.New("resource group store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("resource group store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ResourceGroups,
		Entity:    resourcegroup.Type(),
		ID:        schema.ResourceGroupsID,
		CreatedAt: schema.ResourceGroupsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		global:   d.Gate.GlobalID(),
		graph:    d.Graph,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, resourceGroupScanner{}),
		orders: search.OrderMap[resourcegroup.OrderField]{
			resourcegroup.OrderCreatedAt: search.Col(schema.ResourceGroupsCreatedAt),
			resourcegroup.OrderName:      search.Col(schema.ResourceGroupsName),
		},
	}
	s.rows = resourceGroupRows{s: s}
	return s, nil
}

// toResourceGroup converts a row of a query. The row types of the queries have the same fields.
func toResourceGroup(r sqlgen.GetResourceGroupRow) resourcegroup.ResourceGroup {
	rg := resourcegroup.ResourceGroup{
		ID:                  r.ID,
		Name:                r.Name,
		Description:         optionalString(r.Description.String, r.Description.Valid),
		IsActive:            r.IsActive,
		IsPublic:            r.IsPublic,
		IsDefault:           r.IsDefault,
		UseHostNetwork:      r.UseHostNetwork,
		SchedulingProfileID: r.SchedulingProfileID,
		SessionProfileID:    r.SessionProfileID,
		AllowedSessionTypes: sessionTypes(r.AllowedSessionTypes),
		CreatedAt:           r.CreatedAt.Time,
		UpdatedAt:           r.UpdatedAt.Time,
	}
	return rg
}

func optionalString(s string, valid bool) *string {
	if !valid {
		return nil
	}
	return &s
}

func sessionTypes(in []string) []resourcegroup.SessionType {
	out := make([]resourcegroup.SessionType, len(in))
	for i, t := range in {
		out[i] = resourcegroup.SessionType(t)
	}
	return out
}

func sessionTypeNames(in []resourcegroup.SessionType) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, t := range in {
		out[i] = string(t)
	}
	return out
}

// searchColumns are the columns resourceGroupScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ResourceGroupsID, schema.ResourceGroupsName, schema.ResourceGroupsDescription,
		schema.ResourceGroupsIsActive, schema.ResourceGroupsIsPublic, schema.ResourceGroupsIsDefault,
		schema.ResourceGroupsUseHostNetwork, schema.ResourceGroupsSchedulingProfileID,
		schema.ResourceGroupsSessionProfileID, schema.ResourceGroupsAllowedSessionTypes,
		schema.ResourceGroupsCreatedAt, schema.ResourceGroupsUpdatedAt,
	}
}

// resourceGroupScanner reads a row of resource_groups.
type resourceGroupScanner struct{}

func (resourceGroupScanner) Scan(r search.Row) (resourcegroup.ResourceGroup, error) {
	var rg resourcegroup.ResourceGroup
	var types []string
	if err := r.Scan(&rg.ID, &rg.Name, &rg.Description, &rg.IsActive, &rg.IsPublic, &rg.IsDefault,
		&rg.UseHostNetwork, &rg.SchedulingProfileID, &rg.SessionProfileID, &types, &rg.CreatedAt, &rg.UpdatedAt); err != nil {
		return resourcegroup.ResourceGroup{}, err
	}
	rg.AllowedSessionTypes = sessionTypes(types)
	return rg, nil
}
