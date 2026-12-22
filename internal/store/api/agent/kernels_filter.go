package agentstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// readable is the sessions the acting user may read among those the relations of a scoped search
// reach. The zero value restricts nothing (a global search, and a user that reads every session).
type readable struct {
	restricted bool
	ids        []entity.SessionID
}

// cond limits a kernel to the readable sessions.
func (r readable) cond() search.Cond {
	if !r.restricted {
		return search.Cond{}
	}
	return search.In(schema.KernelsSessionID, r.ids)
}

// relationRefused is the reason a search that has no scope to decide the sessions refuses the
// sessions and kernels filter.
const relationRefused = "the sessions and kernels filter is not supported by this search"

// hasRelation reports whether the filter, or a filter nested in it, has a sessions or kernels filter.
func hasRelation(f agent.Filter) bool {
	if f.Sessions != nil || f.Kernels != nil {
		return true
	}
	for _, list := range [][]agent.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if hasRelation(n) {
				return true
			}
		}
	}
	return false
}

// currentKernelsOnly reports whether no mode of a kernels filter in f names a state, so the
// relations read the current kernels only.
func currentKernelsOnly(f agent.Filter) bool {
	if f.Kernels != nil {
		for _, m := range []*agent.KernelFilter{f.Kernels.Some, f.Kernels.Every, f.Kernels.None} {
			if m != nil && m.State != nil {
				return false
			}
		}
	}
	for _, list := range [][]agent.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if !currentKernelsOnly(n) {
				return false
			}
		}
	}
	return true
}

// readableSessions decides the READ of the sessions that have a kernel on an agent of the
// resource groups. A user that passes every decision reads all of them.
func (s *Store) readableSessions(ctx context.Context, tx pgx.Tx, groups []entity.ResourceGroupID, currentOnly bool) (readable, error) {
	op := agent.RelatedSessionsOperation()
	all, err := s.std.Pipeline.Gate.Unrestricted(ctx, op.Operation)
	if err != nil || all {
		return readable{}, err
	}
	ids, err := s.q.SessionIDsOnResourceGroups(ctx, tx, sqlgen.SessionIDsOnResourceGroupsParams{ResourceGroupIds: agent.IDs(groups), CurrentOnly: currentOnly})
	if err != nil {
		return readable{}, db.TranslateError(err, agent.Type(), errcode.Search)
	}
	runtime := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		runtime[i] = id.Runtime()
	}
	decision, err := s.std.Pipeline.Gate.Bulk(ctx, tx, op, runtime)
	if err != nil {
		return readable{}, err
	}
	out := readable{restricted: true, ids: make([]entity.SessionID, 0, len(decision.Allowed))}
	for _, rt := range decision.Allowed {
		id, err := entity.As[entity.SessionKind](rt)
		if err != nil {
			return readable{}, errcode.NewEntity(agent.Type(), errcode.Search, errcode.Internal).Wrap(err)
		}
		out.ids = append(out.ids, id)
	}
	return out, nil
}

// sessionRelation registers the sessions of an agent: the sessions that have a current kernel on
// it. Two steps: the current kernels of the agent, then the session of each kernel.
func sessionRelation(r readable) search.Relation[agent.SessionFilter] {
	return search.NewRelation(func(f agent.SessionFilter) search.Cond { return sessionCond(sessionFilterOf(f)) },
		search.Link{Child: schema.KernelsAgentID, Parent: schema.AgentsID, Where: search.And(search.Eq(schema.KernelsIsCurrent, true), r.cond())},
		search.Link{Child: schema.SessionsID, Parent: schema.KernelsSessionID, ID: schema.SessionsID},
	)
}

// kernelRelationCond turns a filter on the kernels of an agent into a condition. Each of some,
// every and none that names no state reads the current kernels only, and exists always does, as
// the kernel search does.
func kernelRelationCond(f query.Relation[agent.KernelFilter], r readable) search.Cond {
	one := func(m query.Relation[agent.KernelFilter], current bool) search.Cond {
		link := search.Link{Child: schema.KernelsAgentID, Parent: schema.AgentsID, Where: r.cond()}
		if current {
			link.Where = search.And(search.Eq(schema.KernelsIsCurrent, true), link.Where)
		}
		return search.NewRelation(kernelCond, link).Cond(m)
	}
	var cs []search.Cond
	if f.Some != nil {
		cs = append(cs, one(query.Relation[agent.KernelFilter]{Some: f.Some}, f.Some.State == nil))
	}
	if f.Every != nil {
		cs = append(cs, one(query.Relation[agent.KernelFilter]{Every: f.Every}, f.Every.State == nil))
	}
	if f.None != nil {
		cs = append(cs, one(query.Relation[agent.KernelFilter]{None: f.None}, f.None.State == nil))
	}
	if f.Exists != nil {
		cs = append(cs, one(query.Relation[agent.KernelFilter]{Exists: f.Exists}, true))
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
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
		col  schema.Col[time.Time]
		f    *query.TimeFilter
		cond func(schema.Col[time.Time], query.TimeFilter) search.Cond
	}{
		{schema.KernelsCreatedAt, f.CreatedAt, search.Time}, {schema.KernelsStartedAt, f.StartedAt, search.TimeNullable},
		{schema.KernelsTerminatedAt, f.TerminatedAt, search.TimeNullable},
	} {
		if t.f != nil {
			cs = append(cs, t.cond(t.col, *t.f))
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
