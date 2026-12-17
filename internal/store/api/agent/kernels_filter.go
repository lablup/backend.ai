package agentstore

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// sessionRelation registers the sessions of an agent: the sessions that have a current kernel on
// it. Two steps: the current kernels of the agent, then the session of each kernel.
func sessionRelation() search.Relation[agent.SessionFilter] {
	return search.NewRelation(func(f agent.SessionFilter) search.Cond { return sessionCond(sessionFilterOf(f)) },
		search.Link{Child: schema.KernelsAgentID, Parent: schema.AgentsID, Where: search.Eq(schema.KernelsIsCurrent, true)},
		search.Link{Child: schema.SessionsID, Parent: schema.KernelsSessionID, ID: schema.SessionsID},
	)
}

// kernelRelation registers the kernels of an agent. Without a condition on the state in any of
// the modes of f, only the current kernels are related, as in the kernel search.
func kernelRelation(f query.Relation[agent.KernelFilter]) search.Relation[agent.KernelFilter] {
	link := search.Link{Child: schema.KernelsAgentID, Parent: schema.AgentsID}
	if !relationHasState(f) {
		link.Where = search.Eq(schema.KernelsIsCurrent, true)
	}
	return search.NewRelation(kernelCond, link)
}

func relationHasState(f query.Relation[agent.KernelFilter]) bool {
	for _, m := range []*agent.KernelFilter{f.Some, f.Every, f.None} {
		if m != nil && m.State != nil {
			return true
		}
	}
	return false
}

// kernelCond turns a kernel filter into a condition: the conditions that are set apply together.
func kernelCond(f agent.KernelFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, plainUUIDCond(schema.KernelsID, *f.ID, false))
	}
	if f.SessionID != nil {
		cs = append(cs, uuidCondOf(schema.KernelsSessionID, *f.SessionID, entity.NewID[entity.SessionKind], false))
	}
	if f.KernelGroupID != nil {
		cs = append(cs, plainUUIDCond(schema.KernelsKernelGroupID, *f.KernelGroupID, false))
	}
	if f.AgentID != nil {
		cs = append(cs, uuidCondOf(schema.KernelsAgentID, *f.AgentID, entity.NewID[entity.AgentKind], true))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.KernelsState, f.State, false))
	}
	if f.Result != nil {
		cs = append(cs, enumCond(schema.KernelsResult, f.Result, false))
	}
	for _, t := range []struct {
		col      schema.Col[time.Time]
		f        *query.TimeFilter
		nullable bool
	}{
		{schema.KernelsCreatedAt, f.CreatedAt, false}, {schema.KernelsStartedAt, f.StartedAt, true},
		{schema.KernelsTerminatedAt, f.TerminatedAt, true},
	} {
		if t.f != nil {
			cs = append(cs, timeCond(t.col, *t.f, t.nullable))
		}
	}
	return search.And(cs...)
}

// sessionFilterOf turns the filter of the related sessions into a session filter.
func sessionFilterOf(f agent.SessionFilter) session.Filter {
	return session.Filter{
		EntityID: f.EntityID, Name: f.Name, Kind: enumOf[session.Kind](f.Kind), IsPreemptible: f.IsPreemptible, Tag: f.Tag,
		State: enumOf[session.State](f.State), DesiredState: enumOf[session.DesiredState](f.DesiredState),
		Result: enumOf[session.Result](f.Result), NetworkType: enumOf[session.NetworkType](f.NetworkType),
		NetworkID: f.NetworkID, ProjectID: f.ProjectID, UserID: f.UserID, ResourceGroupID: f.ResourceGroupID,
		SessionGroupID: f.SessionGroupID, ReplicaID: f.ReplicaID, RequestedStartsAt: f.RequestedStartsAt,
		StartedAt: f.StartedAt, TerminatedAt: f.TerminatedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
		Tier: f.Tier, Priority: f.Priority, ClusterSize: f.ClusterSize, BatchTimeoutSec: f.BatchTimeoutSec,
	}
}

// enumOf turns an enum filter of stored values into the filter of the enum type T.
func enumOf[T ~string](f *query.EnumFilter[string]) *query.EnumFilter[T] {
	if f == nil {
		return nil
	}
	conv := func(vs []string) []T {
		if vs == nil {
			return nil
		}
		out := make([]T, len(vs))
		for i, v := range vs {
			out[i] = T(v)
		}
		return out
	}
	one := func(v *string) *T {
		if v == nil {
			return nil
		}
		t := T(*v)
		return &t
	}
	return &query.EnumFilter[T]{Equals: one(f.Equals), NotEquals: one(f.NotEquals), In: conv(f.In), NotIn: conv(f.NotIn)}
}
