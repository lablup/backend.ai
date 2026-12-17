package resourcegroupstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// sessionRow is the id of a session row and the resource group it runs in.
type sessionRow struct {
	ID              entity.SessionID
	ResourceGroupID entity.ResourceGroupID
}

type sessionRowScanner struct{}

func (sessionRowScanner) Scan(r search.Row) (sessionRow, error) {
	var v sessionRow
	err := r.Scan(&v.ID, &v.ResourceGroupID)
	return v, err
}

type sessionRowGroup struct{}

func (sessionRowGroup) ParentOf(v sessionRow) entity.ResourceGroupID { return v.ResourceGroupID }

// sessionLister reads the session ids under resource groups. The rows are read from the
// sessions table by the resource group; the session store is not called.
type sessionLister struct {
	searcher *search.Searcher[sessionRow]
	spec     *search.Spec
	orders   search.OrderMap[session.OrderField]
}

func newSessionLister() (sessionLister, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Sessions,
		Entity:    session.Type(),
		ID:        schema.SessionsID,
		CreatedAt: schema.SessionsCreatedAt,
	})
	if err != nil {
		return sessionLister{}, err
	}
	return sessionLister{
		spec:     spec,
		searcher: search.New(spec, sessionRowScanner{}),
		orders: search.OrderMap[session.OrderField]{
			session.OrderCreatedAt:         search.Col(schema.SessionsCreatedAt),
			session.OrderUpdatedAt:         search.Col(schema.SessionsUpdatedAt),
			session.OrderName:              search.Col(schema.SessionsName),
			session.OrderTier:              search.Col(schema.SessionsTier),
			session.OrderPriority:          search.Col(schema.SessionsPriority),
			session.OrderState:             search.Col(schema.SessionsState),
			session.OrderStartedAt:         search.NullableCol(schema.SessionsStartedAt),
			session.OrderTerminatedAt:      search.NullableCol(schema.SessionsTerminatedAt),
			session.OrderRequestedStartsAt: search.NullableCol(schema.SessionsRequestedStartsAt),
		},
	}, nil
}

// ListSessions reads one page of the session ids under each resource group of in in one
// statement: the filter, the order, the page and the skip apply to each resource group on its
// own. The permission is the READ of each resource group, and a session the acting user may not
// read is left out before the page is cut, so a total counts the sessions the user may read. A
// resource group the user may not read is in Failed with Forbidden. It reads from the standby
// when the standby replayed the write positions of the request and records no audit entry.
func (s *Store) ListSessions(ctx context.Context, in SessionListInput) (resourcegroup.SessionLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, sessionListRead{s: s, in: in})
}

// SessionListInput is the input of ListSessions.
type SessionListInput = resourcegroup.SessionListInput[session.Filter, session.OrderField]

// sessionListRead is the read of ListSessions.
type sessionListRead struct {
	s  *Store
	in SessionListInput
}

func (sessionListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: resourcegroup.ListSessionsOperation()}
}

func (sessionListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r sessionListRead) Parents() []entity.ResourceGroupID { return r.in.ResourceGroups }

// Targets are the sessions of the resource groups; the gate decides the READ of each.
func (r sessionListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ResourceGroupID) ([]entity.RuntimeID, error) {
	ids, err := r.s.q.ListSessionIDsOfResourceGroups(ctx, tx, uuids(parents))
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r sessionListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ResourceGroupID, readable pipeline.Readable) ([]resourcegroup.SessionList, error) {
	l := r.s.sessions
	order, err := search.Resolve(l.spec, l.orders, r.in.Order)
	if err != nil {
		return nil, err
	}
	where := sessionFilterCond(r.in.Filter)
	if !readable.All {
		ids := make([]entity.SessionID, 0, len(readable.IDs))
		for _, rt := range readable.IDs {
			id, err := entity.As[entity.SessionKind](rt)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		where = search.And(where, search.In(schema.SessionsID, ids))
	}
	pages, err := search.Partitioned(ctx, l.searcher, tx, search.Partition[sessionRow, entity.ResourceGroupID]{
		Parents: parents,
		Column:  schema.SessionsResourceGroupID,
		Query: search.Query{
			Where: where, Order: order, Page: r.in.Page, Skip: r.in.Skip,
			Columns: []schema.AnyCol{schema.SessionsID, schema.SessionsResourceGroupID},
		},
		ParentKey: sessionRowGroup{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]resourcegroup.SessionList, len(parents))
	for i, p := range parents {
		page := pages[p]
		ids := make([]entity.SessionID, len(page.Items))
		for j, row := range page.Items {
			ids[j] = row.ID
		}
		out[i] = resourcegroup.SessionList{ResourceGroupID: p, Page: query.Result[entity.SessionID]{Items: ids, Total: page.Total}}
	}
	return out, nil
}

// sessionRelationCond is the condition of the filter of the sessions of a resource group.
func sessionRelationCond(f resourcegroup.SessionFilter) search.Cond {
	return sessionFilterCond(session.Filter{
		EntityID: f.EntityID, Name: f.Name, Kind: enumOf[session.Kind](f.Kind), IsPreemptible: f.IsPreemptible, Tag: f.Tag,
		State: enumOf[session.State](f.State), DesiredState: enumOf[session.DesiredState](f.DesiredState),
		Result: enumOf[session.Result](f.Result), NetworkType: enumOf[session.NetworkType](f.NetworkType),
		NetworkID: f.NetworkID, ProjectID: f.ProjectID, UserID: f.UserID, ResourceGroupID: f.ResourceGroupID,
		SessionGroupID: f.SessionGroupID, ReplicaID: f.ReplicaID, RequestedStartsAt: f.RequestedStartsAt,
		StartedAt: f.StartedAt, TerminatedAt: f.TerminatedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
		Tier: f.Tier, Priority: f.Priority, ClusterSize: f.ClusterSize, BatchTimeoutSec: f.BatchTimeoutSec,
	})
}

// sessionFilterCond turns a session filter into a condition: the conditions that are set
// apply together. Keep it the same as filterCond of internal/store/api/session/search.go.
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
	nested := func(list []session.Filter) []search.Cond {
		out := make([]search.Cond, len(list))
		for i, n := range list {
			out[i] = sessionFilterCond(n)
		}
		return out
	}
	if f.And != nil {
		add(search.And(nested(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(nested(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(nested(f.Not)...)))
	}
	return search.And(cs...)
}

// sessionNot is the not of c on col: a column that may be NULL matches its NULL rows too.
func sessionNot[T comparable](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

func sessionEnumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	anyOf := func(vs []T) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = search.Eq(col, string(v))
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, sessionNot(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, sessionNot(col, anyOf(f.NotIn), nullable))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func sessionTimeCond(col schema.Col[time.Time], f query.TimeFilter, nullable bool) search.Cond {
	if !nullable || f.NotEquals == nil {
		return search.Time(col, f)
	}
	not := sessionNot(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}), true)
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(col, f), not)
}

func sessionIntCond(col schema.Col[int32], f query.IntFilter, nullable bool) search.Cond {
	if !nullable || (f.NotEquals == nil && f.NotIn == nil) {
		return search.Int(col, f)
	}
	var cs []search.Cond
	if f.NotEquals != nil {
		cs = append(cs, sessionNot(col, search.Int(col, query.IntFilter{Equals: f.NotEquals}), true))
		f.NotEquals = nil
	}
	if f.NotIn != nil {
		cs = append(cs, sessionNot(col, search.Int(col, query.IntFilter{In: f.NotIn}), true))
		f.NotIn = nil
	}
	if !f.IsEmpty() {
		cs = append(cs, search.Int(col, f))
	}
	return search.And(cs...)
}

func sessionUUIDCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	return sessionUUIDCondOf(col, f, entity.NewID[K], nullable)
}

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
		cs = append(cs, sessionNot(col, search.Eq(col, wrap(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, sessionNot(col, search.Or(anyOf(f.NotIn)...), nullable))
	}
	return search.And(cs...)
}
