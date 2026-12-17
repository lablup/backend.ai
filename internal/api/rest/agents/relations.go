package agentsrest

import (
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

func relatedSessionFilter(f gen.SessionFilter) (agent.SessionFilter, error) {
	out := agent.SessionFilter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), IsPreemptible: f.IsPreemptible,
		NetworkID: restfilter.UUID((*restfilter.UUIDInput)(f.NetworkId)), ProjectID: restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)), ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		SessionGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.SessionGroupId)), ReplicaID: restfilter.UUID((*restfilter.UUIDInput)(f.ReplicaId)),
		RequestedStartsAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.RequestedStartsAt)),
		StartedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.StartedAt)),
		TerminatedAt:      restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt)),
		CreatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:         restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Name:              restfilter.String((*restfilter.StringInput)(f.Name)), Tag: restfilter.String((*restfilter.StringInput)(f.Tag)),
		Tier: restfilter.Int((*restfilter.IntInput)(f.Tier)), Priority: restfilter.Int((*restfilter.IntInput)(f.Priority)),
		ClusterSize: restfilter.Int((*restfilter.IntInput)(f.ClusterSize)), BatchTimeoutSec: restfilter.Int((*restfilter.IntInput)(f.BatchTimeoutSec)),
	}
	var err error
	if s := f.SessionType; s != nil {
		if out.Kind, err = restfilter.EnumFilter[gen.SessionType, string](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionType])(s)); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = restfilter.EnumFilter[gen.SessionState, string](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = restfilter.EnumFilter[gen.SessionDesiredState, string](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionDesiredState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.Result; s != nil {
		if out.Result, err = restfilter.EnumFilter[gen.SessionResult, string](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionResult])(s)); err != nil {
			return out, err
		}
	}
	if s := f.NetworkType; s != nil {
		if out.NetworkType, err = restfilter.EnumFilter[gen.SessionNetworkType, string](invalidSessionSearch, (*restfilter.EnumInput[gen.SessionNetworkType])(s)); err != nil {
			return out, err
		}
	}
	return out, nil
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
