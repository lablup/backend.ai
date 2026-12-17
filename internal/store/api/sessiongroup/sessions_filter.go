package sessiongroupstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/sessiongroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// sessionFilterCond turns a filter into a condition: the conditions that are set apply together.
func sessionFilterCond(f session.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(sessionUUIDCond(schema.SessionsID, *f.EntityID, false))
	}
	if f.Name != nil {
		add(search.Match(schema.SessionsName, *f.Name))
	}
	if f.Kind != nil {
		add(sessionEnumCond(schema.SessionsSessionType, f.Kind, false))
	}
	if f.IsPreemptible != nil {
		add(search.Eq(schema.SessionsIsPreemptible, *f.IsPreemptible))
	}
	if f.Tag != nil {
		add(search.MatchNullable(schema.SessionsTag, *f.Tag))
	}
	if f.State != nil {
		add(sessionEnumCond(schema.SessionsState, f.State, false))
	}
	if f.DesiredState != nil {
		add(sessionEnumCond(schema.SessionsDesiredState, f.DesiredState, false))
	}
	if f.Result != nil {
		add(sessionEnumCond(schema.SessionsResult, f.Result, false))
	}
	if f.NetworkType != nil {
		add(sessionEnumCond(schema.SessionsNetworkType, f.NetworkType, true))
	}
	if f.NetworkID != nil {
		add(sessionUUIDCond(schema.SessionsNetworkID, *f.NetworkID, true))
	}
	if f.ProjectID != nil {
		add(sessionUUIDCond(schema.SessionsProjectID, *f.ProjectID, false))
	}
	if f.UserID != nil {
		add(sessionUUIDCond(schema.SessionsUserID, *f.UserID, true))
	}
	if f.ResourceGroupID != nil {
		add(sessionUUIDCond(schema.SessionsResourceGroupID, *f.ResourceGroupID, false))
	}
	if f.SessionGroupID != nil {
		add(sessionUUIDCond(schema.SessionsSessionGroupID, *f.SessionGroupID, true))
	}
	if f.ReplicaID != nil {
		add(sessionPlainUUIDCond(schema.SessionsReplicaID, *f.ReplicaID, true))
	}
	for _, t := range []struct {
		col      schema.Col[time.Time]
		f        *query.TimeFilter
		nullable bool
	}{
		{schema.SessionsRequestedStartsAt, f.RequestedStartsAt, true}, {schema.SessionsStartedAt, f.StartedAt, true},
		{schema.SessionsTerminatedAt, f.TerminatedAt, true}, {schema.SessionsCreatedAt, f.CreatedAt, false},
		{schema.SessionsUpdatedAt, f.UpdatedAt, false},
	} {
		if t.f != nil {
			add(sessionTimeCond(t.col, *t.f, t.nullable))
		}
	}
	for _, n := range []struct {
		col      schema.Col[int32]
		f        *query.IntFilter
		nullable bool
	}{
		{schema.SessionsTier, f.Tier, false}, {schema.SessionsPriority, f.Priority, false},
		{schema.SessionsClusterSize, f.ClusterSize, false}, {schema.SessionsBatchTimeoutSec, f.BatchTimeoutSec, true},
	} {
		if n.f != nil {
			add(sessionIntCond(n.col, *n.f, n.nullable))
		}
	}
	if f.Labels != nil {
		add(search.Labels(session.Type(), *f.Labels))
	}
	if f.And != nil {
		add(search.And(sessionFilterConds(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(sessionFilterConds(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(sessionFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func sessionFilterConds(fs []session.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = sessionFilterCond(f)
	}
	return out
}

// sessionEnumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too.
func sessionEnumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, sessionNotEnum(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, sessionEnumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, sessionNotEnum(col, sessionEnumAnyOf(col, f.NotIn), nullable))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func sessionEnumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

func sessionNotEnum(col schema.Col[string], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// sessionNotCond is the not of c on col: a column that may be NULL matches its NULL rows too.
func sessionNotCond[T comparable](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// sessionTimeCond turns a time filter on col into a condition. The NotEquals of a column that may be
// NULL matches its NULL rows too.
func sessionTimeCond(col schema.Col[time.Time], f query.TimeFilter, nullable bool) search.Cond {
	if !nullable || f.NotEquals == nil {
		return search.Time(col, f)
	}
	not := sessionNotCond(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}), true)
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(col, f), not)
}

// sessionIntCond turns an integer filter on col into a condition. The not operators of a column that
// may be NULL match its NULL rows too.
func sessionIntCond(col schema.Col[int32], f query.IntFilter, nullable bool) search.Cond {
	if !nullable || (f.NotEquals == nil && f.NotIn == nil) {
		return search.Int(col, f)
	}
	var cs []search.Cond
	if f.NotEquals != nil {
		cs = append(cs, sessionNotCond(col, search.Int(col, query.IntFilter{Equals: f.NotEquals}), true))
		f.NotEquals = nil
	}
	if f.NotIn != nil {
		cs = append(cs, sessionNotCond(col, search.Int(col, query.IntFilter{In: f.NotIn}), true))
		f.NotIn = nil
	}
	if !f.IsEmpty() {
		cs = append(cs, search.Int(col, f))
	}
	return search.And(cs...)
}

// sessionUUIDCond turns a UUID filter on a typed id column into a condition.
func sessionUUIDCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	return sessionUUIDCondOf(col, f, entity.NewID[K], nullable)
}

// sessionPlainUUIDCond turns a UUID filter on a uuid column into a condition.
func sessionPlainUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter, nullable bool) search.Cond {
	return sessionUUIDCondOf(col, f, func(id uuid.UUID) uuid.UUID { return id }, nullable)
}

func sessionUUIDCondOf[T comparable](col schema.Col[T], f query.UUIDFilter, wrap func(uuid.UUID) T, nullable bool) search.Cond {
	anyOf := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, wrap(id))
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, wrap(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, sessionNotCond(col, search.Eq(col, wrap(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, sessionNotCond(col, search.Or(anyOf(f.NotIn)...), nullable))
	}
	return search.And(cs...)
}

// readable is the sessions the acting user may read among those the relations of a scoped search
// reach. The zero value restricts nothing (a global search, and a user that reads every session).
type readable struct {
	restricted bool
	ids        []entity.SessionID
}

// cond limits a session to the readable ones.
func (r readable) cond() search.Cond {
	if !r.restricted {
		return search.Cond{}
	}
	return search.In(schema.SessionsID, r.ids)
}

// hasSessions reports whether the filter, or a filter nested in it, has a sessions filter.
func hasSessions(f sessiongroup.Filter) bool {
	if f.Sessions != nil {
		return true
	}
	for _, list := range [][]sessiongroup.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if hasSessions(n) {
				return true
			}
		}
	}
	return false
}

// readableSessions decides the READ of the sessions of the groups in the scopes (the project and
// user scopes of the search). A user that passes every decision reads all of them.
func (s *Store) readableSessions(ctx context.Context, tx pgx.Tx, scopes []entity.RuntimeID) (readable, error) {
	op := sessiongroup.RelatedSessionsOperation()
	all, err := s.std.Pipeline.Gate.Unrestricted(ctx, op.Operation)
	if err != nil || all {
		return readable{}, err
	}
	var arg sqlgen.SessionIDsOfScopesParams
	for _, sc := range scopes {
		switch sc.Type {
		case entity.ProjectKind{}.Type():
			arg.ProjectIds = append(arg.ProjectIds, sc.UUID)
		case entity.UserKind{}.Type():
			arg.UserIds = append(arg.UserIds, sc.UUID)
		}
	}
	ids, err := s.q.SessionIDsOfScopes(ctx, tx, arg)
	if err != nil {
		return readable{}, db.TranslateError(err, sessiongroup.Type(), errcode.Search)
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
			return readable{}, errcode.NewEntity(sessiongroup.Type(), errcode.Search, errcode.Internal).Wrap(err)
		}
		out.ids = append(out.ids, id)
	}
	return out, nil
}

// sessionRelation registers the sessions of a session group: the sessions whose group is the row.
func sessionRelation(r readable) search.Relation[sessiongroup.SessionFilter] {
	return search.NewRelation(func(f sessiongroup.SessionFilter) search.Cond { return sessionFilterCond(sessionFilterOf(f)) },
		search.Link{Child: schema.SessionsSessionGroupID, Parent: schema.SessionGroupsID, ID: schema.SessionsID, Where: r.cond()},
	)
}

// sessionFilterOf turns the filter of the related sessions into a session filter.
func sessionFilterOf(f sessiongroup.SessionFilter) session.Filter {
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
