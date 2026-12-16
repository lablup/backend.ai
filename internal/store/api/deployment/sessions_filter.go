package deploymentstore

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// sessionFilterCond turns a filter into a condition: the conditions that are set apply together.
func sessionFilterCond(f session.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(sessUuidCond(schema.SessionsID, *f.EntityID, false))
	}
	if f.Name != nil {
		add(search.Match(schema.SessionsName, *f.Name))
	}
	if f.Kind != nil {
		add(sessEnumCond(schema.SessionsSessionType, f.Kind, false))
	}
	if f.IsPreemptible != nil {
		add(search.Eq(schema.SessionsIsPreemptible, *f.IsPreemptible))
	}
	if f.Tag != nil {
		add(search.MatchNullable(schema.SessionsTag, *f.Tag))
	}
	if f.State != nil {
		add(sessEnumCond(schema.SessionsState, f.State, false))
	}
	if f.DesiredState != nil {
		add(sessEnumCond(schema.SessionsDesiredState, f.DesiredState, false))
	}
	if f.Result != nil {
		add(sessEnumCond(schema.SessionsResult, f.Result, false))
	}
	if f.NetworkType != nil {
		add(sessEnumCond(schema.SessionsNetworkType, f.NetworkType, true))
	}
	if f.NetworkID != nil {
		add(sessUuidCond(schema.SessionsNetworkID, *f.NetworkID, true))
	}
	if f.ProjectID != nil {
		add(sessUuidCond(schema.SessionsProjectID, *f.ProjectID, false))
	}
	if f.UserID != nil {
		add(sessUuidCond(schema.SessionsUserID, *f.UserID, true))
	}
	if f.ResourceGroupID != nil {
		add(sessUuidCond(schema.SessionsResourceGroupID, *f.ResourceGroupID, false))
	}
	if f.SessionGroupID != nil {
		add(sessUuidCond(schema.SessionsSessionGroupID, *f.SessionGroupID, true))
	}
	if f.ReplicaID != nil {
		add(sessPlainUUIDCond(schema.SessionsReplicaID, *f.ReplicaID, true))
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
			add(sessTimeCond(t.col, *t.f, t.nullable))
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
			add(sessIntCond(n.col, *n.f, n.nullable))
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

// sessEnumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too.
func sessEnumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, sessNotEnum(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, sessEnumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, sessNotEnum(col, sessEnumAnyOf(col, f.NotIn), nullable))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func sessEnumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

func sessNotEnum(col schema.Col[string], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// sessNotCond is the not of c on col: a column that may be NULL matches its NULL rows too.
func sessNotCond[T comparable](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// sessTimeCond turns a time filter on col into a condition. The NotEquals of a column that may be
// NULL matches its NULL rows too.
func sessTimeCond(col schema.Col[time.Time], f query.TimeFilter, nullable bool) search.Cond {
	if !nullable || f.NotEquals == nil {
		return search.Time(col, f)
	}
	not := sessNotCond(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}), true)
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(col, f), not)
}

// sessIntCond turns an integer filter on col into a condition. The not operators of a column that
// may be NULL match its NULL rows too.
func sessIntCond(col schema.Col[int32], f query.IntFilter, nullable bool) search.Cond {
	if !nullable || (f.NotEquals == nil && f.NotIn == nil) {
		return search.Int(col, f)
	}
	var cs []search.Cond
	if f.NotEquals != nil {
		cs = append(cs, sessNotCond(col, search.Int(col, query.IntFilter{Equals: f.NotEquals}), true))
		f.NotEquals = nil
	}
	if f.NotIn != nil {
		cs = append(cs, sessNotCond(col, search.Int(col, query.IntFilter{In: f.NotIn}), true))
		f.NotIn = nil
	}
	if !f.IsEmpty() {
		cs = append(cs, search.Int(col, f))
	}
	return search.And(cs...)
}

// sessUuidCond turns a UUID filter on a typed id column into a condition.
func sessUuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	return sessUuidCondOf(col, f, entity.NewID[K], nullable)
}

// sessPlainUUIDCond turns a UUID filter on a uuid column into a condition.
func sessPlainUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter, nullable bool) search.Cond {
	return sessUuidCondOf(col, f, func(id uuid.UUID) uuid.UUID { return id }, nullable)
}

func sessUuidCondOf[T comparable](col schema.Col[T], f query.UUIDFilter, wrap func(uuid.UUID) T, nullable bool) search.Cond {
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
		cs = append(cs, sessNotCond(col, search.Eq(col, wrap(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, sessNotCond(col, search.Or(anyOf(f.NotIn)...), nullable))
	}
	return search.And(cs...)
}
