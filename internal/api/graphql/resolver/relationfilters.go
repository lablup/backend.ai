package resolver

import (
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

// sessionFilterFields are the conditions of a related session, with the fields of
// agent.SessionFilter and sessiongroup.SessionFilter in their order.
type sessionFilterFields struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	Kind              *query.EnumFilter[string]
	IsPreemptible     *bool
	Tag               *query.StringFilter
	State             *query.EnumFilter[string]
	DesiredState      *query.EnumFilter[string]
	Result            *query.EnumFilter[string]
	NetworkType       *query.EnumFilter[string]
	NetworkID         *query.UUIDFilter
	ProjectID         *query.UUIDFilter
	UserID            *query.UUIDFilter
	ResourceGroupID   *query.UUIDFilter
	SessionGroupID    *query.UUIDFilter
	ReplicaID         *query.UUIDFilter
	RequestedStartsAt *query.TimeFilter
	StartedAt         *query.TimeFilter
	TerminatedAt      *query.TimeFilter
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
	Tier              *query.IntFilter
	Priority          *query.IntFilter
	ClusterSize       *query.IntFilter
	BatchTimeoutSec   *query.IntFilter
}

// relatedSessionFilter converts the filter on the fields of a related session.
func relatedSessionFilter(f gen.SessionFilter) sessionFilterFields {
	out := sessionFilterFields{
		EntityID: uuidFilter(f.EntityID), NetworkID: uuidFilter(f.NetworkID), ProjectID: uuidFilter(f.ProjectID),
		UserID: uuidFilter(f.UserID), ResourceGroupID: uuidFilter(f.ResourceGroupID), SessionGroupID: uuidFilter(f.SessionGroupID),
		ReplicaID: uuidFilter(f.ReplicaID), Name: stringFilter(f.Name), Tag: stringFilter(f.Tag), IsPreemptible: f.IsPreemptible,
		RequestedStartsAt: timeFilter(f.RequestedStartsAt), StartedAt: timeFilter(f.StartedAt), TerminatedAt: timeFilter(f.TerminatedAt),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Tier: intFilter(f.Tier), Priority: intFilter(f.Priority), ClusterSize: intFilter(f.ClusterSize),
		BatchTimeoutSec: intFilter(f.BatchTimeoutSec),
	}
	if e := f.SessionType; e != nil {
		out.Kind = enumFilter[gen.SessionType, string](e.Equals, e.NotEquals, e.In, e.NotIn)
	}
	if e := f.State; e != nil {
		out.State = enumFilter[gen.SessionState, string](e.Equals, e.NotEquals, e.In, e.NotIn)
	}
	if e := f.DesiredState; e != nil {
		out.DesiredState = enumFilter[gen.SessionDesiredState, string](e.Equals, e.NotEquals, e.In, e.NotIn)
	}
	if e := f.Result; e != nil {
		out.Result = enumFilter[gen.SessionResult, string](e.Equals, e.NotEquals, e.In, e.NotIn)
	}
	if e := f.NetworkType; e != nil {
		out.NetworkType = enumFilter[gen.SessionNetworkType, string](e.Equals, e.NotEquals, e.In, e.NotIn)
	}
	return out
}

// agentSessionRelationFilter converts a filter on the sessions of an agent. A nil filter is nil.
func agentSessionRelationFilter(f *gen.SessionRelationFilter) (*query.Relation[agent.SessionFilter], error) {
	if f == nil {
		return nil, nil
	}
	return deploymentRelation(f.Some, f.Every, f.None, f.Exists, func(s gen.SessionFilter) (agent.SessionFilter, error) {
		return agent.SessionFilter(relatedSessionFilter(s)), nil
	})
}

// sessionGroupSessionRelationFilter converts a filter on the sessions of a session group. A nil
// filter is nil.
func sessionGroupSessionRelationFilter(f *gen.SessionRelationFilter) (*query.Relation[sessiongroup.SessionFilter], error) {
	if f == nil {
		return nil, nil
	}
	return deploymentRelation(f.Some, f.Every, f.None, f.Exists, func(s gen.SessionFilter) (sessiongroup.SessionFilter, error) {
		return sessiongroup.SessionFilter(relatedSessionFilter(s)), nil
	})
}

// agentKernelRelationFilter converts a filter on the kernels of an agent. A nil filter is nil.
func agentKernelRelationFilter(f *gen.KernelRelationFilter) (*query.Relation[agent.KernelFilter], error) {
	if f == nil {
		return nil, nil
	}
	return deploymentRelation(f.Some, f.Every, f.None, f.Exists, func(k gen.KernelFilter) (agent.KernelFilter, error) {
		out := agent.KernelFilter{
			ID: uuidFilter(k.FieldID), SessionID: uuidFilter(k.SessionID), KernelGroupID: uuidFilter(k.KernelGroupID),
			AgentID: uuidFilter(k.AgentID), CreatedAt: timeFilter(k.CreatedAt), StartedAt: timeFilter(k.StartedAt),
			TerminatedAt: timeFilter(k.TerminatedAt),
		}
		if e := k.State; e != nil {
			out.State = enumFilter[gen.KernelState, string](e.Equals, e.NotEquals, e.In, e.NotIn)
		}
		if e := k.Result; e != nil {
			out.Result = enumFilter[gen.SessionResult, string](e.Equals, e.NotEquals, e.In, e.NotIn)
		}
		return out, nil
	})
}

// kernelGroupEnvironRelationFilter converts a filter on the environment variables of the kernel
// groups. A nil filter is nil.
func kernelGroupEnvironRelationFilter(f *gen.KernelGroupEnvironRelationFilter) (*query.Relation[session.KernelGroupEnvironFilter], error) {
	if f == nil {
		return nil, nil
	}
	return deploymentRelation(f.Some, f.Every, f.None, f.Exists, func(e gen.KernelGroupEnvironFilter) (session.KernelGroupEnvironFilter, error) {
		return session.KernelGroupEnvironFilter{ID: uuidFilter(e.FieldID), Key: stringFilter(e.Key)}, nil
	})
}

// kernelGroupResourceSlotRelationFilter converts a filter on the resource slots of the kernel
// groups. A nil filter is nil.
func kernelGroupResourceSlotRelationFilter(f *gen.KernelGroupResourceSlotRelationFilter) (*query.Relation[session.KernelGroupResourceSlotFilter], error) {
	if f == nil {
		return nil, nil
	}
	return deploymentRelation(f.Some, f.Every, f.None, f.Exists, func(r gen.KernelGroupResourceSlotFilter) (session.KernelGroupResourceSlotFilter, error) {
		return session.KernelGroupResourceSlotFilter{ID: uuidFilter(r.FieldID), SlotName: stringFilter(r.SlotName), Quantity: decimalFilter(r.Quantity)}, nil
	})
}
