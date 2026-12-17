package sessiongroupsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/sessiongroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

// sessionRelation converts a filter on the sessions of a group. A nil filter is nil.
func sessionRelation(f *gen.SessionRelationFilter) (*query.Relation[sessiongroup.SessionFilter], error) {
	if f == nil {
		return nil, nil
	}
	out := &query.Relation[sessiongroup.SessionFilter]{Exists: f.Exists}
	for _, e := range []struct {
		in  *gen.SessionFilter
		out **sessiongroup.SessionFilter
	}{{f.Some, &out.Some}, {f.Every, &out.Every}, {f.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := sessionFilter(*e.in)
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}

// sessionFilter converts the filter on the fields of a session.
func sessionFilter(f gen.SessionFilter) (sessiongroup.SessionFilter, error) {
	out := sessiongroup.SessionFilter{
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
		if out.Kind, err = restfilter.EnumFilter[gen.SessionType, string](invalid, (*restfilter.EnumInput[gen.SessionType])(s)); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = restfilter.EnumFilter[gen.SessionState, string](invalid, (*restfilter.EnumInput[gen.SessionState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = restfilter.EnumFilter[gen.SessionDesiredState, string](invalid, (*restfilter.EnumInput[gen.SessionDesiredState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.Result; s != nil {
		if out.Result, err = restfilter.EnumFilter[gen.SessionResult, string](invalid, (*restfilter.EnumInput[gen.SessionResult])(s)); err != nil {
			return out, err
		}
	}
	if s := f.NetworkType; s != nil {
		if out.NetworkType, err = restfilter.EnumFilter[gen.SessionNetworkType, string](invalid, (*restfilter.EnumInput[gen.SessionNetworkType])(s)); err != nil {
			return out, err
		}
	}
	return out, nil
}
