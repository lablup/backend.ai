package resourcegroupstore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// existsRelated is the condition of a relation filter that asks for a related row.
func existsRelated[F any](child schema.Col[entity.ResourceGroupID]) search.Cond {
	yes := true
	return search.NewRelation(func(F) search.Cond { return search.Cond{} }, search.Link{Child: child, Parent: schema.ResourceGroupsID}).
		Cond(query.Relation[F]{Exists: &yes})
}

func TestFilterColumns(t *testing.T) {
	spec, _ := resourcegroupstore.SpecOf(declaringStore(t, nil))
	id, at, yes := uuid.Must(uuid.NewV7()), time.Unix(0, 0), true
	name := query.StringFilter{Equals: new("a")}
	// The description and the session profile may be NULL: only a not operator tells a nullable
	// condition apart.
	notName := query.StringFilter{NotEquals: new("a")}
	ids := &query.UUIDFilter{Equals: &id}
	labels := query.EntityLabelRelationFilter{Exists: &yes}
	searchtest.CheckFilterColumns(t, spec, resourcegroupstore.NewFilters(), map[string]searchtest.FilterCase[resourcegroup.Filter]{
		"EntityID": {
			Filter: resourcegroup.Filter{EntityID: ids},
			Want:   search.Eq(schema.ResourceGroupsID, entity.NewID[entity.ResourceGroupKind](id)),
		},
		"Name":        {Filter: resourcegroup.Filter{Name: &name}, Want: search.Match(schema.ResourceGroupsName, name)},
		"Description": {Filter: resourcegroup.Filter{Description: &notName}, Want: search.MatchNullable(schema.ResourceGroupsDescription, notName)},
		"IsActive":    {Filter: resourcegroup.Filter{IsActive: &yes}, Want: search.Eq(schema.ResourceGroupsIsActive, true)},
		"IsPublic":    {Filter: resourcegroup.Filter{IsPublic: &yes}, Want: search.Eq(schema.ResourceGroupsIsPublic, true)},
		"IsDefault":   {Filter: resourcegroup.Filter{IsDefault: &yes}, Want: search.Eq(schema.ResourceGroupsIsDefault, true)},
		"SchedulingProfileID": {
			Filter: resourcegroup.Filter{SchedulingProfileID: ids},
			Want:   search.Eq(schema.ResourceGroupsSchedulingProfileID, entity.NewID[entity.SchedulingProfileKind](id)),
		},
		"SessionProfileID": {
			Filter: resourcegroup.Filter{SessionProfileID: &query.UUIDFilter{NotEquals: &id}},
			Want: search.NotOrNull(schema.ResourceGroupsSessionProfileID,
				search.Eq(schema.ResourceGroupsSessionProfileID, entity.NewID[entity.SessionProfileKind](id))),
		},
		"CreatedAt": {
			Filter: resourcegroup.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.ResourceGroupsCreatedAt, query.TimeFilter{After: &at}),
		},
		"Labels": {Filter: resourcegroup.Filter{Labels: &labels}, Want: search.Labels(resourcegroup.Type(), labels)},
		"Domains": {
			Filter: resourcegroup.Filter{Domains: &query.Relation[resourcegroup.RelationFilter[entity.DomainKind]]{Exists: &yes}},
			Want:   existsRelated[resourcegroup.RelationFilter[entity.DomainKind]](schema.DomainResourceGroupRelationsResourceGroupID),
		},
		"Projects": {
			Filter: resourcegroup.Filter{Projects: &query.Relation[resourcegroup.RelationFilter[entity.ProjectKind]]{Exists: &yes}},
			Want:   existsRelated[resourcegroup.RelationFilter[entity.ProjectKind]](schema.ProjectResourceGroupRelationsResourceGroupID),
		},
		"Users": {
			Filter: resourcegroup.Filter{Users: &query.Relation[resourcegroup.RelationFilter[entity.UserKind]]{Exists: &yes}},
			Want:   existsRelated[resourcegroup.RelationFilter[entity.UserKind]](schema.UserResourceGroupRelationsResourceGroupID),
		},
		"Sessions": {
			Filter: resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: &yes}},
			Want:   existsRelated[resourcegroup.SessionFilter](schema.SessionsResourceGroupID),
		},
		"Deployments": {
			Filter: resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{Exists: &yes}},
			Want:   existsRelated[resourcegroup.DeploymentFilter](schema.DeploymentsResourceGroupID),
		},
	})
}

// relationCases are the cases of the filter of the relations of one scope kind.
func relationCases[K resourcegroup.ScopeKind](scope schema.Col[entity.ID[K]], group schema.Col[entity.ResourceGroupID]) map[string]searchtest.FilterCase[resourcegroup.RelationFilter[K]] {
	id := uuid.Must(uuid.NewV7())
	ids := &query.UUIDFilter{Equals: &id}
	return map[string]searchtest.FilterCase[resourcegroup.RelationFilter[K]]{
		"ScopeID": {Filter: resourcegroup.RelationFilter[K]{ScopeID: ids}, Want: search.Eq(scope, entity.NewID[K](id))},
		"ResourceGroupID": {
			Filter: resourcegroup.RelationFilter[K]{ResourceGroupID: ids},
			Want:   search.Eq(group, entity.NewID[entity.ResourceGroupKind](id)),
		},
	}
}

func TestRelationFilterColumns(t *testing.T) {
	store := declaringStore(t, nil)
	t.Run("domains", func(t *testing.T) {
		r := store.Domains()
		searchtest.CheckFilterColumns(t, resourcegroupstore.RelationSpecOf(r), resourcegroupstore.NewRelationFilters(r),
			relationCases(schema.DomainResourceGroupRelationsDomainID, schema.DomainResourceGroupRelationsResourceGroupID))
	})
	t.Run("projects", func(t *testing.T) {
		r := store.Projects()
		searchtest.CheckFilterColumns(t, resourcegroupstore.RelationSpecOf(r), resourcegroupstore.NewRelationFilters(r),
			relationCases(schema.ProjectResourceGroupRelationsProjectID, schema.ProjectResourceGroupRelationsResourceGroupID))
	})
	t.Run("users", func(t *testing.T) {
		r := store.Users()
		searchtest.CheckFilterColumns(t, resourcegroupstore.RelationSpecOf(r), resourcegroupstore.NewRelationFilters(r),
			relationCases(schema.UserResourceGroupRelationsUserID, schema.UserResourceGroupRelationsResourceGroupID))
	})
}

func TestStorageVolumeFilterColumns(t *testing.T) {
	spec := resourcegroupstore.VolumeSpecOf(declaringStore(t, nil).StorageVolumes())
	id, yes := uuid.Must(uuid.NewV7()), true
	ids := &query.UUIDFilter{Equals: &id}
	searchtest.CheckFilterColumns(t, spec, resourcegroupstore.NewVolumeFilters(), map[string]searchtest.FilterCase[resourcegroup.StorageVolumeFilter]{
		"ResourceGroupID": {
			Filter: resourcegroup.StorageVolumeFilter{ResourceGroupID: ids},
			Want:   search.Eq(schema.ResourceGroupStorageVolumeRelationsResourceGroupID, entity.NewID[entity.ResourceGroupKind](id)),
		},
		"StorageVolumeID": {
			Filter: resourcegroup.StorageVolumeFilter{StorageVolumeID: ids},
			Want:   search.Eq(schema.ResourceGroupStorageVolumeRelationsStorageVolumeID, entity.NewID[entity.StorageVolumeKind](id)),
		},
		"Enabled": {
			Filter: resourcegroup.StorageVolumeFilter{Enabled: &yes},
			Want:   search.Eq(schema.ResourceGroupStorageVolumeRelationsEnabled, true),
		},
		"IsDefault": {
			Filter: resourcegroup.StorageVolumeFilter{IsDefault: &yes},
			Want:   search.Eq(schema.ResourceGroupStorageVolumeRelationsIsDefault, true),
		},
	})
}
