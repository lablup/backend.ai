package agentstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func TestFilterColumns(t *testing.T) {
	spec, _ := agentstore.SpecOf(buildStore(t, nil, rbacstore.Singletons{}))
	id, yes := uuid.Must(uuid.NewV7()), true
	name := query.StringFilter{Equals: new("a")}
	// The region may be NULL: only a not operator tells a nullable condition apart.
	notName := query.StringFilter{NotEquals: new("a")}
	ids := &query.UUIDFilter{Equals: &id}
	alive := agent.StatusAlive
	labels := query.EntityLabelRelationFilter{Exists: &yes}
	current := search.Eq(schema.KernelsIsCurrent, true)
	searchtest.CheckFilterColumns(t, spec, agentstore.NewFilters(), map[string]searchtest.FilterCase[agent.Filter]{
		"EntityID": {
			Filter: agent.Filter{EntityID: ids},
			Want:   search.Eq(schema.AgentsID, entity.NewID[entity.AgentKind](id)),
		},
		"Name": {Filter: agent.Filter{Name: &name}, Want: search.Match(schema.AgentsName, name)},
		"Status": {
			Filter: agent.Filter{Status: &query.EnumFilter[agent.Status]{Equals: &alive}},
			Want: search.Exists(schema.RuntimeObjectsTargetID, search.And(
				search.Eq(schema.RuntimeObjectsTargetType, "agent"), search.Eq(schema.RuntimeObjectsObservedState, string(alive)))),
		},
		"Schedulable": {Filter: agent.Filter{Schedulable: &yes}, Want: search.Eq(schema.AgentsSchedulable, true)},
		"ResourceGroupID": {
			Filter: agent.Filter{ResourceGroupID: ids},
			Want:   search.Eq(schema.AgentsResourceGroupID, entity.NewID[entity.ResourceGroupKind](id)),
		},
		"Architecture": {Filter: agent.Filter{Architecture: &name}, Want: search.Match(schema.AgentsArchitecture, name)},
		"Region":       {Filter: agent.Filter{Region: &notName}, Want: search.MatchNullable(schema.AgentsRegion, notName)},
		"Labels":       {Filter: agent.Filter{Labels: &labels}, Want: search.Labels(agent.Type(), labels)},
		"Sessions": {
			Filter: agent.Filter{Sessions: &query.Relation[agent.SessionFilter]{Exists: &yes}},
			Want: search.NewRelation(func(agent.SessionFilter) search.Cond { return search.Cond{} },
				search.Link{Child: schema.KernelsAgentID, Parent: schema.AgentsID, Where: current},
				search.Link{Child: schema.SessionsID, Parent: schema.KernelsSessionID, ID: schema.SessionsID},
			).Cond(query.Relation[agent.SessionFilter]{Exists: &yes}),
		},
		"Kernels": {
			Filter: agent.Filter{Kernels: &query.Relation[agent.KernelFilter]{Exists: &yes}},
			Want: search.NewRelation(func(agent.KernelFilter) search.Cond { return search.Cond{} },
				search.Link{Child: schema.KernelsAgentID, Parent: schema.AgentsID, Where: current},
			).Cond(query.Relation[agent.KernelFilter]{Exists: &yes}),
		},
	})
}
