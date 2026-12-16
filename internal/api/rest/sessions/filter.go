package sessionsrest

import (
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// invalidSearch is the error of a filter the session search cannot apply.
func invalidSearch(msg string) error { return sessionapi.InvalidInput(errcode.Search, msg) }

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	return restfilter.UUID((*restfilter.UUIDInput)(f))
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	return restfilter.DateTime((*restfilter.DateTimeInput)(f))
}

func stringFilter(f *gen.StringFilter) *query.StringFilter {
	return restfilter.String((*restfilter.StringInput)(f))
}

func intFilter(f *gen.IntFilter) *query.IntFilter {
	return restfilter.Int((*restfilter.IntInput)(f))
}

func enumFilter[G restfilter.Enum, D ~string](f *restfilter.EnumInput[G]) (*query.EnumFilter[D], error) {
	return restfilter.EnumFilter[G, D](invalidSearch, f)
}

func labelFilter(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt: (*restfilter.DateTimeInput)(f.CreatedAt), EntityID: (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType), ID: (*restfilter.UUIDInput)(f.Id),
		Key: (*restfilter.StringInput)(f.Key), UpdatedAt: (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value: (*restfilter.StringInput)(f.Value),
	}
}

func labelsFilter(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Every: labelFilter(f.Every), Exists: f.Exists, None: labelFilter(f.None), Some: labelFilter(f.Some),
	})
}

// filter converts the filter of a search. A filter of a kernel group relation, which the search
// does not read, is a 400 and not ignored.
func filter(f gen.AdminSessionFilter) (session.Filter, error) {
	if f.KernelGroupEnviron != nil || f.KernelGroupResourceSlots != nil {
		return session.Filter{}, sessionapi.InvalidFilter("a filter on the environ or the resource slots of the kernel groups is not supported")
	}
	out := session.Filter{
		EntityID: uuidFilter(f.Id), IsPreemptible: f.IsPreemptible, NetworkID: uuidFilter(f.NetworkId),
		ProjectID: uuidFilter(f.ProjectId), UserID: uuidFilter(f.UserId), ResourceGroupID: uuidFilter(f.ResourceGroupId),
		SessionGroupID: uuidFilter(f.SessionGroupId), ReplicaID: uuidFilter(f.ReplicaId),
		RequestedStartsAt: timeFilter(f.RequestedStartsAt), StartedAt: timeFilter(f.StartedAt),
		TerminatedAt: timeFilter(f.TerminatedAt), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Name: stringFilter(f.Name), Tag: stringFilter(f.Tag), Tier: intFilter(f.Tier), Priority: intFilter(f.Priority),
		ClusterSize: intFilter(f.ClusterSize), BatchTimeoutSec: intFilter(f.BatchTimeoutSec), Labels: labelsFilter(f.Labels),
	}
	var err error
	if s := f.SessionType; s != nil {
		if out.Kind, err = enumFilter[gen.SessionType, session.Kind]((*restfilter.EnumInput[gen.SessionType])(s)); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.SessionState, session.State]((*restfilter.EnumInput[gen.SessionState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.SessionDesiredState, session.DesiredState]((*restfilter.EnumInput[gen.SessionDesiredState])(s)); err != nil {
			return out, err
		}
	}
	if s := f.Result; s != nil {
		if out.Result, err = enumFilter[gen.SessionResult, session.Result]((*restfilter.EnumInput[gen.SessionResult])(s)); err != nil {
			return out, err
		}
	}
	if s := f.NetworkType; s != nil {
		if out.NetworkType, err = enumFilter[gen.SessionNetworkType, session.NetworkType]((*restfilter.EnumInput[gen.SessionNetworkType])(s)); err != nil {
			return out, err
		}
	}
	if out.And, err = nested(f.AND, filter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, filter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, filter)
	return out, err
}

func scopedFilter(f gen.ScopedSessionFilter) (session.Filter, error) {
	out, err := filter(gen.AdminSessionFilter{
		BatchTimeoutSec: f.BatchTimeoutSec, ClusterSize: f.ClusterSize, CreatedAt: f.CreatedAt, DesiredState: f.DesiredState,
		Id: f.Id, IsPreemptible: f.IsPreemptible, KernelGroupEnviron: f.KernelGroupEnviron,
		KernelGroupResourceSlots: f.KernelGroupResourceSlots, Labels: f.Labels, Name: f.Name, NetworkId: f.NetworkId,
		NetworkType: f.NetworkType, Priority: f.Priority, ProjectId: f.ProjectId, ReplicaId: f.ReplicaId,
		RequestedStartsAt: f.RequestedStartsAt, ResourceGroupId: f.ResourceGroupId, Result: f.Result,
		SessionGroupId: f.SessionGroupId, SessionType: f.SessionType, StartedAt: f.StartedAt, State: f.State, Tag: f.Tag,
		TerminatedAt: f.TerminatedAt, Tier: f.Tier, UpdatedAt: f.UpdatedAt, UserId: f.UserId,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, scopedFilter)
	return out, err
}

func nested[F any](list *[]F, convert func(F) (session.Filter, error)) ([]session.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]session.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func kernelGroupQuery(b *gen.SearchKernelGroupsOfSessionInput) (session.KernelGroupQuery, error) {
	var q session.KernelGroupQuery
	if b == nil {
		return q, nil
	}
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return q, err
	}
	q.Page = page
	if f := b.Filter; f != nil {
		q.Filter = session.KernelGroupFilter{ID: uuidFilter(f.Id), ImageID: uuidFilter(f.ImageId), CreatedAt: timeFilter(f.CreatedAt)}
		q.Filter.Role = stringFilter(f.Role)
	}
	if b.OrderBy != nil {
		for _, o := range *b.OrderBy {
			for _, e := range []struct {
				d *gen.OrderDirection
				f session.KernelGroupOrderField
			}{{o.Role, session.KernelGroupOrderRole}, {o.CreatedAt, session.KernelGroupOrderCreatedAt}} {
				if e.d == nil {
					continue
				}
				d, err := restfilter.Direction(invalidSearch, *e.d)
				if err != nil {
					return q, err
				}
				q.Order = append(q.Order, query.Order[session.KernelGroupOrderField]{Field: e.f, Direction: d})
			}
		}
	}
	return q, nil
}

func kernelQuery(b *gen.SearchKernelsOfSessionInput) (session.KernelQuery, error) {
	var q session.KernelQuery
	if b == nil {
		return q, nil
	}
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return q, err
	}
	q.Page = page
	if f := b.Filter; f != nil {
		q.Filter = session.KernelFilter{
			ID: uuidFilter(f.Id), SessionID: uuidFilter(f.SessionId), KernelGroupID: uuidFilter(f.KernelGroupId), AgentID: uuidFilter(f.AgentId),
			CreatedAt: timeFilter(f.CreatedAt), StartedAt: timeFilter(f.StartedAt), TerminatedAt: timeFilter(f.TerminatedAt),
		}
		if s := f.State; s != nil {
			if q.Filter.State, err = enumFilter[gen.KernelState, string]((*restfilter.EnumInput[gen.KernelState])(s)); err != nil {
				return q, err
			}
		}
		if s := f.Result; s != nil {
			if q.Filter.Result, err = enumFilter[gen.SessionResult, session.Result]((*restfilter.EnumInput[gen.SessionResult])(s)); err != nil {
				return q, err
			}
		}
	}
	if b.OrderBy != nil {
		for _, o := range *b.OrderBy {
			for _, e := range []struct {
				d *gen.OrderDirection
				f session.KernelOrderField
			}{
				{o.CreatedAt, session.KernelOrderCreatedAt}, {o.TerminatedAt, session.KernelOrderTerminatedAt},
				{o.StateChangedAt, session.KernelOrderStateChangedAt}, {o.ClusterIdx, session.KernelOrderClusterIdx},
			} {
				if e.d == nil {
					continue
				}
				d, err := restfilter.Direction(invalidSearch, *e.d)
				if err != nil {
					return q, err
				}
				q.Order = append(q.Order, query.Order[session.KernelOrderField]{Field: e.f, Direction: d})
			}
		}
	}
	return q, nil
}
