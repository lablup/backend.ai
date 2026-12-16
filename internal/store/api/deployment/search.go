package deploymentstore

import (
	"reflect"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f deployment.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DeploymentsName, *f.Name))
	}
	if f.DomainID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsDomainID, *f.DomainID))
	}
	if f.ProjectID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsProjectID, *f.ProjectID))
	}
	if f.ResourceGroupID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsResourceGroupID, *f.ResourceGroupID))
	}
	if f.CreatorID != nil {
		cs = append(cs, nullableUUIDCond(schema.DeploymentsCreatorID, *f.CreatorID))
	}
	if f.OwnerID != nil {
		cs = append(cs, uuidCond(schema.DeploymentsOwnerID, *f.OwnerID))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.DeploymentsDesiredState, f.DesiredState))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.DeploymentsState, f.State))
	}
	if f.Strategy != nil {
		cs = append(cs, search.Match(schema.DeploymentsStrategy, *f.Strategy))
	}
	if f.OpenToPublic != nil {
		cs = append(cs, search.Eq(schema.DeploymentsOpenToPublic, *f.OpenToPublic))
	}
	if f.URL != nil {
		cs = append(cs, search.MatchNullable(schema.DeploymentsURL, *f.URL))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentsUpdatedAt, *f.UpdatedAt))
	}
	if f.TerminatedAt != nil {
		cs = append(cs, nullableTime(schema.DeploymentsTerminatedAt, *f.TerminatedAt))
	}
	if f.Tags != nil {
		cs = append(cs, search.ArrayAny(schema.DeploymentsTags, *f.Tags))
	}
	if f.ReplicaCount != nil {
		cs = append(cs, search.Int(schema.DeploymentsReplicaCount, *f.ReplicaCount))
	}
	if f.DesiredReplicaCount != nil {
		cs = append(cs, search.Int(schema.DeploymentsDesiredReplicaCount, *f.DesiredReplicaCount))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(deployment.Type(), *f.Labels))
	}
	if f.Revisions != nil {
		cs = append(cs, relationCond(schema.DeploymentRevisionsDeploymentID, *f.Revisions, revisionCond))
	}
	if f.Replicas != nil {
		cs = append(cs, relationCond(schema.ReplicasDeploymentID, *f.Replicas, replicaCond))
	}
	if f.Agents != nil {
		cs = append(cs, relationCond(schema.AgentDeploymentRelationsDeploymentID, *f.Agents, agentCond))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []deployment.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// enumCond turns an enum filter on a NOT NULL column into a condition.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(enumAnyOf(col, f.NotIn)))
	}
	if len(cs) == 0 {
		// A filter with no operator is rejected, as an empty string filter is.
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	id := entity.NewID[K]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[K](id))
	}
	return out
}

// nullableUUIDCond is uuidCond for a nullable column: a not operator matches the NULL rows.
func nullableUUIDCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[K](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, entity.NewID[K](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

// nullableTime is search.Time for a nullable column: a not-equals matches the NULL rows.
func nullableTime(col schema.Col[time.Time], f query.TimeFilter) search.Cond {
	if f.NotEquals == nil {
		return search.Time(col, f)
	}
	rest := f
	rest.NotEquals = nil
	notEquals := search.NotOrNull(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}))
	if rest == (query.TimeFilter{}) {
		return notEquals
	}
	return search.And(search.Time(col, rest), notEquals)
}

// relationCond turns a filter on a to-many relation into a condition: some is an Exists, none
// its negation, every the negation of an Exists of the rows that do not match, and exists tells
// whether there is a row. A mode with no condition is invalid.
func relationCond[C comparable, F any](join schema.Col[C], r deployment.Relation[F], cond func(F) search.Cond) search.Cond {
	one := func(f *F) search.Cond {
		c := cond(*f)
		if reflect.ValueOf(c).IsZero() {
			return search.Invalid("some, every and none of a relation filter need at least one condition")
		}
		return c
	}
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, one(r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, one(r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(one(r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.Cond{})
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// agentCond is the condition of a filter on the link of an agent.
func agentCond(f deployment.AgentFilter) search.Cond {
	var cs []search.Cond
	if f.AgentID != nil {
		cs = append(cs, uuidFilterCond(schema.AgentDeploymentRelationsAgentID, *f.AgentID, entity.NewID[entity.AgentKind], false))
	}
	if f.DeploymentID != nil {
		cs = append(cs, uuidFilterCond(schema.AgentDeploymentRelationsDeploymentID, *f.DeploymentID, entity.NewID[entity.DeploymentKind], false))
	}
	return search.And(cs...)
}

func mapConds[F any](fs []F, cond func(F) search.Cond) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = cond(f)
	}
	return out
}
