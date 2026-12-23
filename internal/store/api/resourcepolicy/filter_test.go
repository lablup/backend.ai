package resourcepolicystore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	resourcepolicystore "github.com/lablup/backend.ai/internal/store/api/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// existsReady is the condition of a relation filter that asks for a related row: the rows of
// the table of child that name the policy and are ready.
func existsReady[F any](child schema.Col[entity.ResourcePolicyID], state schema.Col[string]) search.Cond {
	has := true
	return search.NewRelation(func(F) search.Cond { return search.Cond{} }, search.Link{Child: child, Parent: schema.ResourcePoliciesID}).
		WithDefault(func(F) search.Cond { return search.Eq(state, "ready") }).
		Cond(query.Relation[F]{Exists: &has})
}

func TestFilterColumns(t *testing.T) {
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.ResourcePolicies, Entity: resourcepolicy.Type(),
		ID: schema.ResourcePoliciesID, CreatedAt: schema.ResourcePoliciesCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	id, at, has := uuid.Must(uuid.NewV7()), time.Unix(0, 0), true
	name := stringEq("a")
	labels := query.EntityLabelRelationFilter{Exists: &has}
	// The integer columns may be NULL: only a not operator tells a nullable condition apart.
	one := int64(1)
	n := &query.IntFilter{NotEquals: &one}
	intCase := func(f resourcepolicy.Filter, col schema.Col[int32]) searchtest.FilterCase[resourcepolicy.Filter] {
		return searchtest.FilterCase[resourcepolicy.Filter]{Filter: f, Want: search.IntNullable(col, *n)}
	}
	searchtest.CheckFilterColumns(t, spec, resourcepolicystore.NewFilters(), map[string]searchtest.FilterCase[resourcepolicy.Filter]{
		"EntityID": {
			Filter: resourcepolicy.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.ResourcePoliciesID, entity.NewID[entity.ResourcePolicyKind](id)),
		},
		"Name": {
			Filter: resourcepolicy.Filter{Name: name},
			Want:   search.Match(schema.ResourcePoliciesName, *name),
		},
		"CreatedAt": {
			Filter: resourcepolicy.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.ResourcePoliciesCreatedAt, query.TimeFilter{After: &at}),
		},
		"MaxConcurrentSessions":     intCase(resourcepolicy.Filter{MaxConcurrentSessions: n}, schema.ResourcePoliciesMaxConcurrentSessions),
		"MaxConcurrentSftpSessions": intCase(resourcepolicy.Filter{MaxConcurrentSftpSessions: n}, schema.ResourcePoliciesMaxConcurrentSftpSessions),
		"MaxContainersPerSession":   intCase(resourcepolicy.Filter{MaxContainersPerSession: n}, schema.ResourcePoliciesMaxContainersPerSession),
		"MaxPendingSessionCount":    intCase(resourcepolicy.Filter{MaxPendingSessionCount: n}, schema.ResourcePoliciesMaxPendingSessionCount),
		"MaxTier":                   intCase(resourcepolicy.Filter{MaxTier: n}, schema.ResourcePoliciesMaxTier),
		"ContainerUidMin":           intCase(resourcepolicy.Filter{ContainerUidMin: n}, schema.ResourcePoliciesContainerUidMin),
		"ContainerUidMax":           intCase(resourcepolicy.Filter{ContainerUidMax: n}, schema.ResourcePoliciesContainerUidMax),
		"MaxSessionCountPerModelSession": intCase(resourcepolicy.Filter{MaxSessionCountPerModelSession: n},
			schema.ResourcePoliciesMaxSessionCountPerModelSession),
		"MaxCustomizedImageCount": intCase(resourcepolicy.Filter{MaxCustomizedImageCount: n}, schema.ResourcePoliciesMaxCustomizedImageCount),
		"MaxConcurrentLogins":     intCase(resourcepolicy.Filter{MaxConcurrentLogins: n}, schema.ResourcePoliciesMaxConcurrentLogins),
		"MaxNetworkCount":         intCase(resourcepolicy.Filter{MaxNetworkCount: n}, schema.ResourcePoliciesMaxNetworkCount),
		"AllowSudo": {
			Filter: resourcepolicy.Filter{AllowSudo: &has},
			Want:   search.Eq(schema.ResourcePoliciesAllowSudo, true),
		},
		"Labels": {
			Filter: resourcepolicy.Filter{Labels: &labels},
			Want:   search.Labels(resourcepolicy.Type(), labels),
		},
		"Users": {
			Filter: resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Exists: &has}},
			Want:   existsReady[resourcepolicy.UserFilter](schema.UsersResourcePolicyID, schema.UsersState),
		},
		"Projects": {
			Filter: resourcepolicy.Filter{Projects: &query.Relation[resourcepolicy.ProjectFilter]{Exists: &has}},
			Want:   existsReady[resourcepolicy.ProjectFilter](schema.ProjectsResourcePolicyID, schema.ProjectsState),
		},
		"Domains": {
			Filter: resourcepolicy.Filter{Domains: &query.Relation[resourcepolicy.DomainFilter]{Exists: &has}},
			Want:   existsReady[resourcepolicy.DomainFilter](schema.DomainsResourcePolicyID, schema.DomainsState),
		},
	})
}
