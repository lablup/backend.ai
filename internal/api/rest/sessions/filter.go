package sessionsrest

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// validEnum is a generated enum type: the request validation does not check its values.
type validEnum interface {
	~string
	Valid() bool
}

func enumFilter[G validEnum, D ~string](equals, notEquals *G, in, notIn *[]G) (*query.EnumFilter[D], error) {
	out := &query.EnumFilter[D]{}
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, sessionapi.InvalidInput(errcode.Search, fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		res := make([]D, len(*vs))
		for i, v := range *vs {
			c, err := one(&v)
			if err != nil {
				return nil, err
			}
			res[i] = *c
		}
		return res, nil
	}
	var err error
	if out.Equals, err = one(equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(notEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(in); err != nil {
		return nil, err
	}
	out.NotIn, err = many(notIn)
	return out, err
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, sessionapi.InvalidInput(errcode.Search, sessionapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}

// filter converts the filter of a search. A filter of an integer column, a label or a kernel
// group relation is rejected rather than ignored.
func filter(f gen.AdminSessionFilter) (session.Filter, error) {
	if f.Tier != nil || f.Priority != nil || f.ClusterSize != nil || f.BatchTimeoutSec != nil {
		return session.Filter{}, session.NotSupported(errcode.Search, "an integer filter")
	}
	if f.Labels != nil || f.KernelGroupEnviron != nil || f.KernelGroupResourceSlots != nil {
		return session.Filter{}, session.NotSupported(errcode.Search, "a label or kernel group filter")
	}
	out := session.Filter{
		EntityID: uuidFilter(f.Id), IsPreemptible: f.IsPreemptible, NetworkID: uuidFilter(f.NetworkId),
		ProjectID: uuidFilter(f.ProjectId), UserID: uuidFilter(f.UserId), ResourceGroupID: uuidFilter(f.ResourceGroupId),
		SessionGroupID: uuidFilter(f.SessionGroupId), ReplicaID: uuidFilter(f.ReplicaId),
		RequestedStartsAt: timeFilter(f.RequestedStartsAt), StartedAt: timeFilter(f.StartedAt),
		TerminatedAt: timeFilter(f.TerminatedAt), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	var err error
	if out.Name, err = stringFilter(f.Name); err != nil {
		return out, err
	}
	if out.Tag, err = stringFilter(f.Tag); err != nil {
		return out, err
	}
	if s := f.SessionType; s != nil {
		if out.Kind, err = enumFilter[gen.SessionType, session.Kind](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.SessionState, session.State](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.SessionDesiredState, session.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.Result; s != nil {
		if out.Result, err = enumFilter[gen.SessionResult, session.Result](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.NetworkType; s != nil {
		if out.NetworkType, err = enumFilter[gen.SessionNetworkType, session.NetworkType](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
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
		if q.Filter.Role, err = stringFilter(f.Role); err != nil {
			return q, err
		}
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
				d, err := direction(*e.d)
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
			if q.Filter.State, err = enumFilter[gen.KernelState, string](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
				return q, err
			}
		}
		if s := f.Result; s != nil {
			if q.Filter.Result, err = enumFilter[gen.SessionResult, session.Result](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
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
				d, err := direction(*e.d)
				if err != nil {
					return q, err
				}
				q.Order = append(q.Order, query.Order[session.KernelOrderField]{Field: e.f, Direction: d})
			}
		}
	}
	return q, nil
}
