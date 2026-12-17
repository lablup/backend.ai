package agentsrest

import (
	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/kernelapi"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// relationIn has the fields of a generated relation filter on the filter I of one related row.
type relationIn[I any] struct {
	Every  *I
	Exists *bool
	None   *I
	Some   *I
}

// relationOf converts a relation filter: conv converts the filter of one mode.
func relationOf[I, O any](f relationIn[I], conv func(I) (O, error)) (*query.Relation[O], error) {
	out := &query.Relation[O]{Exists: f.Exists}
	for _, e := range []struct {
		in  *I
		out **O
	}{{f.Some, &out.Some}, {f.Every, &out.Every}, {f.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := conv(*e.in)
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}

// sessionRelation converts a filter on the sessions of an agent. A nil filter is nil.
func sessionRelation(f *gen.SessionRelationFilter) (*query.Relation[agent.SessionFilter], error) {
	if f == nil {
		return nil, nil
	}
	return relationOf(relationIn[gen.SessionFilter](*f), relatedSessionFilter)
}

// kernelRelation converts a filter on the kernels of an agent. A nil filter is nil.
func kernelRelation(f *gen.KernelRelationFilter) (*query.Relation[agent.KernelFilter], error) {
	if f == nil {
		return nil, nil
	}
	return relationOf(relationIn[gen.KernelFilter](*f), relatedKernelFilter)
}

// relatedSessionFilter converts the filter on the fields of a related session. The enum values
// stay the stored strings, and an unknown one is an error of the agent.
func relatedSessionFilter(f gen.SessionFilter) (agent.SessionFilter, error) {
	out, err := sessionFilterWith(f, agentapi.InvalidFilter)
	if err != nil {
		return agent.SessionFilter{}, err
	}
	return agent.SessionFilter{
		EntityID: out.EntityID, Name: out.Name, Kind: enumString(out.Kind), IsPreemptible: out.IsPreemptible, Tag: out.Tag,
		State: enumString(out.State), DesiredState: enumString(out.DesiredState), Result: enumString(out.Result),
		NetworkType: enumString(out.NetworkType), NetworkID: out.NetworkID, ProjectID: out.ProjectID, UserID: out.UserID,
		ResourceGroupID: out.ResourceGroupID, SessionGroupID: out.SessionGroupID, ReplicaID: out.ReplicaID,
		RequestedStartsAt: out.RequestedStartsAt, StartedAt: out.StartedAt, TerminatedAt: out.TerminatedAt,
		CreatedAt: out.CreatedAt, UpdatedAt: out.UpdatedAt, Tier: out.Tier, Priority: out.Priority,
		ClusterSize: out.ClusterSize, BatchTimeoutSec: out.BatchTimeoutSec,
	}, nil
}

// enumString turns an enum filter into the filter of the stored strings.
func enumString[T ~string](f *query.EnumFilter[T]) *query.EnumFilter[string] {
	if f == nil {
		return nil
	}
	conv := func(vs []T) []string {
		if vs == nil {
			return nil
		}
		out := make([]string, len(vs))
		for i, v := range vs {
			out[i] = string(v)
		}
		return out
	}
	one := func(v *T) *string {
		if v == nil {
			return nil
		}
		s := string(*v)
		return &s
	}
	return &query.EnumFilter[string]{Equals: one(f.Equals), NotEquals: one(f.NotEquals), In: conv(f.In), NotIn: conv(f.NotIn)}
}

// relatedKernelFilter converts the filter on the fields of a related kernel.
func relatedKernelFilter(f gen.KernelFilter) (agent.KernelFilter, error) {
	out := agent.KernelFilter{
		ID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), SessionID: restfilter.UUID((*restfilter.UUIDInput)(f.SessionId)),
		KernelGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.KernelGroupId)), AgentID: restfilter.UUID((*restfilter.UUIDInput)(f.AgentId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), StartedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.StartedAt)),
		TerminatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt)),
	}
	var err error
	if f.State != nil {
		if out.State, err = restfilter.EnumFilter[gen.KernelState, string](kernelapi.InvalidFilter, (*restfilter.EnumInput[gen.KernelState])(f.State)); err != nil {
			return out, err
		}
	}
	if f.Result != nil {
		out.Result, err = restfilter.EnumFilter[gen.SessionResult, string](kernelapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionResult])(f.Result))
	}
	return out, err
}
