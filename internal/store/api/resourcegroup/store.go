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
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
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
	q        *sqlgen.Queries
	groups   *groupcluster.Writer
	devices  *devicecount.Store
	spec     *search.Spec
	searcher *search.Searcher[resourcegroup.ResourceGroup]
	orders   search.OrderMap[resourcegroup.OrderField]
	sessions sessionLister

	domains    *RelationStore[entity.DomainKind]
	projects   *RelationStore[entity.ProjectKind]
	users      *RelationStore[entity.UserKind]
	volumes    *StorageVolumeStore
	domainAsg  *AssignmentStore[entity.DomainKind]
	projectAsg *AssignmentStore[entity.ProjectKind]
	userAsg    *AssignmentStore[entity.UserKind]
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
		ScopeLinks: map[entity.Type]search.ScopeLink{
			entity.DomainKind{}.Type(): {
				Key:   schema.DomainResourceGroupRelationsResourceGroupID,
				Scope: schema.DomainResourceGroupRelationsDomainID,
			},
			entity.ProjectKind{}.Type(): {
				Key:   schema.ProjectResourceGroupRelationsResourceGroupID,
				Scope: schema.ProjectResourceGroupRelationsProjectID,
			},
			entity.UserKind{}.Type(): {
				Key:   schema.UserResourceGroupRelationsResourceGroupID,
				Scope: schema.UserResourceGroupRelationsUserID,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		groups:   groupcluster.New(),
		devices:  devicecount.New(),
		spec:     spec,
		searcher: search.New(spec, resourceGroupScanner{}),
		orders: search.OrderMap[resourcegroup.OrderField]{
			resourcegroup.OrderCreatedAt: search.Col(schema.ResourceGroupsCreatedAt),
			resourcegroup.OrderName:      search.Col(schema.ResourceGroupsName),
		},
	}
	s.rows = resourceGroupRows{s: s}
	if s.sessions, err = newSessionLister(); err != nil {
		return nil, err
	}
	if err := s.buildRelations(); err != nil {
		return nil, err
	}
	return s, nil
}

// buildRelations builds the stores of the relations and of the assignments.
func (s *Store) buildRelations() error {
	var err error
	if s.domains, err = newRelationStore[entity.DomainKind](s, domainSQL{q: s.q}, domainRelationTable()); err != nil {
		return err
	}
	if s.projects, err = newRelationStore[entity.ProjectKind](s, projectSQL{q: s.q}, projectRelationTable()); err != nil {
		return err
	}
	if s.users, err = newRelationStore[entity.UserKind](s, userSQL{q: s.q}, userRelationTable()); err != nil {
		return err
	}
	if s.volumes, err = newStorageVolumeStore(s); err != nil {
		return err
	}
	s.domainAsg = &AssignmentStore[entity.DomainKind]{s: s, sql: domainSQL{q: s.q}}
	s.projectAsg = &AssignmentStore[entity.ProjectKind]{s: s, sql: projectSQL{q: s.q}}
	s.userAsg = &AssignmentStore[entity.UserKind]{s: s, sql: userSQL{q: s.q}}
	return nil
}

// Domains returns the store of the relation of resource groups and domains.
func (s *Store) Domains() *RelationStore[entity.DomainKind] { return s.domains }

// Projects returns the store of the relation of resource groups and projects.
func (s *Store) Projects() *RelationStore[entity.ProjectKind] { return s.projects }

// Users returns the store of the relation of resource groups and users.
func (s *Store) Users() *RelationStore[entity.UserKind] { return s.users }

// StorageVolumes returns the store of the relation of resource groups and storage volumes.
func (s *Store) StorageVolumes() *StorageVolumeStore { return s.volumes }

// DomainAssignments returns the store of the assignments of the domains.
func (s *Store) DomainAssignments() *AssignmentStore[entity.DomainKind] { return s.domainAsg }

// ProjectAssignments returns the store of the assignments of the projects.
func (s *Store) ProjectAssignments() *AssignmentStore[entity.ProjectKind] { return s.projectAsg }

// UserAssignments returns the store of the assignments of the users.
func (s *Store) UserAssignments() *AssignmentStore[entity.UserKind] { return s.userAsg }

// toResourceGroup converts a row of a query. The row types of the queries have the same fields.
func toResourceGroup(r sqlgen.GetResourceGroupRow) resourcegroup.ResourceGroup {
	rg := resourcegroup.ResourceGroup{
		ID:                     r.ID,
		Name:                   r.Name,
		Description:            optionalString(r.Description.String, r.Description.Valid),
		IsActive:               r.IsActive,
		IsPublic:               r.IsPublic,
		IsDefault:              r.IsDefault,
		UseHostNetwork:         r.UseHostNetwork,
		NetworkDriver:          optionalString(r.NetworkDriver.String, r.NetworkDriver.Valid),
		SchedulingProfileID:    r.SchedulingProfileID,
		SessionProfileID:       r.SessionProfileID,
		AllowedSessionTypes:    sessionTypes(r.AllowedSessionTypes),
		ExecutionEnvironmentID: r.ExecutionEnvironmentID,
		NodeLabelValues:        r.NodeLabelValues,
		CreatedAt:              r.CreatedAt.Time,
		UpdatedAt:              r.UpdatedAt.Time,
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
		schema.ResourceGroupsUseHostNetwork, schema.ResourceGroupsNetworkDriver, schema.ResourceGroupsSchedulingProfileID,
		schema.ResourceGroupsSessionProfileID, schema.ResourceGroupsAllowedSessionTypes,
		schema.ResourceGroupsCreatedAt, schema.ResourceGroupsUpdatedAt, schema.ResourceGroupsExecutionEnvironmentID,
	}
}

// resourceGroupScanner reads a row of resource_groups. Rows.Fill adds the node label values.
type resourceGroupScanner struct{}

func (resourceGroupScanner) Scan(r search.Row) (resourcegroup.ResourceGroup, error) {
	var rg resourcegroup.ResourceGroup
	var types []string
	if err := r.Scan(&rg.ID, &rg.Name, &rg.Description, &rg.IsActive, &rg.IsPublic, &rg.IsDefault,
		&rg.UseHostNetwork, &rg.NetworkDriver, &rg.SchedulingProfileID, &rg.SessionProfileID, &types, &rg.CreatedAt, &rg.UpdatedAt, &rg.ExecutionEnvironmentID); err != nil {
		return resourcegroup.ResourceGroup{}, err
	}
	rg.AllowedSessionTypes = sessionTypes(types)
	rg.NodeLabelValues = []string{}
	return rg, nil
}
