package sessionstore

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ScopedSearch searches the sessions of the domains, projects and users in scopes. The caller
// needs the READ of the sessions in every scope, and the sessions of a domain are those of its
// projects. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []session.Scope, in session.SearchInput) (query.Result[session.Session], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// ListUnder reads the sessions of one scope, the list field under a parent. The gate is the one
// of ScopedSearch, but a parent the acting user may not read has an empty page, not an error.
// A read records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope session.Scope, in session.SearchInput) (query.Result[session.Session], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: session.ScopedSearchOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, scopedRead{s: s, scopes: []session.Scope{scope}, in: in})
}

// MySearch searches the sessions of the acting user.
func (s *Store) MySearch(ctx context.Context, in session.SearchInput) (query.Result[session.Session], error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[session.Session]{}, errcode.NewEntity(session.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearch(ctx, []session.Scope{session.UserScope(user.ID)}, in)
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []session.Scope
	in     session.SearchInput
}

func (r scopedRead) ids() []entity.RuntimeID {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return ids
}

func (r scopedRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: session.ScopedSearchOperation(), Scopes: r.ids()}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[session.Session], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[session.Session]{}, err
	}
	scopes, err := r.s.rowScopes(ctx, tx, g.Scopes)
	if err != nil {
		return query.Result[session.Session]{}, err
	}
	if len(scopes) == 0 {
		return query.Result[session.Session]{Items: []session.Session{}}, nil
	}
	return r.s.searcher.Scoped(ctx, tx, scopes, q)
}

// rowScopes turns the scopes of a request into the scopes the sessions table has a column for:
// the projects and the users, and the projects of each domain.
func (s *Store) rowScopes(ctx context.Context, tx pgx.Tx, scopes []entity.RuntimeID) ([]entity.RuntimeID, error) {
	var out []entity.RuntimeID
	var domains []uuid.UUID
	for _, sc := range scopes {
		if sc.Type == (entity.DomainKind{}).Type() {
			domains = append(domains, sc.UUID)
			continue
		}
		out = append(out, sc)
	}
	if len(domains) > 0 {
		ids, err := s.q.ProjectsOfDomains(ctx, tx, domains)
		if err != nil {
			return nil, db.TranslateError(err, session.Type(), errcode.Search)
		}
		for _, id := range ids {
			out = append(out, id.Runtime())
		}
	}
	return slices.Compact(sortedRuntimeIDs(out)), nil
}

func sortedRuntimeIDs(ids []entity.RuntimeID) []entity.RuntimeID {
	slices.SortFunc(ids, func(a, b entity.RuntimeID) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), bytes.Compare(a.UUID[:], b.UUID[:]))
	})
	return ids
}

func (s *Store) searchQuery(in session.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f session.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(uuidCond(schema.SessionsID, *f.EntityID, false))
	}
	if f.Name != nil {
		add(search.Match(schema.SessionsName, *f.Name))
	}
	if f.Kind != nil {
		add(enumCond(schema.SessionsSessionType, f.Kind, false))
	}
	if f.IsPreemptible != nil {
		add(search.Eq(schema.SessionsIsPreemptible, *f.IsPreemptible))
	}
	if f.Tag != nil {
		add(search.MatchNullable(schema.SessionsTag, *f.Tag))
	}
	if f.State != nil {
		add(enumCond(schema.SessionsState, f.State, false))
	}
	if f.DesiredState != nil {
		add(enumCond(schema.SessionsDesiredState, f.DesiredState, false))
	}
	if f.Result != nil {
		add(enumCond(schema.SessionsResult, f.Result, false))
	}
	if f.NetworkType != nil {
		add(enumCond(schema.SessionsNetworkType, f.NetworkType, true))
	}
	if f.NetworkID != nil {
		add(uuidCond(schema.SessionsNetworkID, *f.NetworkID, true))
	}
	if f.ProjectID != nil {
		add(uuidCond(schema.SessionsProjectID, *f.ProjectID, false))
	}
	if f.UserID != nil {
		add(uuidCond(schema.SessionsUserID, *f.UserID, true))
	}
	if f.ResourceGroupID != nil {
		add(uuidCond(schema.SessionsResourceGroupID, *f.ResourceGroupID, false))
	}
	if f.SessionGroupID != nil {
		add(uuidCond(schema.SessionsSessionGroupID, *f.SessionGroupID, true))
	}
	if f.ReplicaID != nil {
		add(plainUUIDCond(schema.SessionsReplicaID, *f.ReplicaID, true))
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
			add(timeCond(t.col, *t.f, t.nullable))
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
			add(intCond(n.col, *n.f, n.nullable))
		}
	}
	if f.Labels != nil {
		add(search.Labels(session.Type(), *f.Labels))
	}
	if f.KernelGroupEnviron != nil {
		add(kernelGroupRelation(kernelGroupEnvironCond, schema.KernelGroupEnvironKernelGroupID).Cond(*f.KernelGroupEnviron))
	}
	if f.KernelGroupResourceSlots != nil {
		add(kernelGroupRelation(kernelGroupSlotCond, schema.KernelGroupResourceSlotsKernelGroupID).Cond(*f.KernelGroupResourceSlots))
	}
	if f.And != nil {
		add(search.And(s.filterConds(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(s.filterConds(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(s.filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func (s *Store) filterConds(fs []session.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, notEnum(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, notEnum(col, enumAnyOf(col, f.NotIn), nullable))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

func notEnum(col schema.Col[string], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// notCond is the not of c on col: a column that may be NULL matches its NULL rows too.
func notCond[T comparable](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// timeCond turns a time filter on col into a condition. The NotEquals of a column that may be
// NULL matches its NULL rows too.
func timeCond(col schema.Col[time.Time], f query.TimeFilter, nullable bool) search.Cond {
	if !nullable || f.NotEquals == nil {
		return search.Time(col, f)
	}
	not := notCond(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}), true)
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(col, f), not)
}

// intCond turns an integer filter on col into a condition. The not operators of a column that
// may be NULL match its NULL rows too.
func intCond(col schema.Col[int32], f query.IntFilter, nullable bool) search.Cond {
	if !nullable || (f.NotEquals == nil && f.NotIn == nil) {
		return search.Int(col, f)
	}
	var cs []search.Cond
	if f.NotEquals != nil {
		cs = append(cs, notCond(col, search.Int(col, query.IntFilter{Equals: f.NotEquals}), true))
		f.NotEquals = nil
	}
	if f.NotIn != nil {
		cs = append(cs, notCond(col, search.Int(col, query.IntFilter{In: f.NotIn}), true))
		f.NotIn = nil
	}
	if !f.IsEmpty() {
		cs = append(cs, search.Int(col, f))
	}
	return search.And(cs...)
}

// uuidCond turns a UUID filter on a typed id column into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	return uuidCondOf(col, f, entity.NewID[K], nullable)
}

// plainUUIDCond turns a UUID filter on a uuid column into a condition.
func plainUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter, nullable bool) search.Cond {
	return uuidCondOf(col, f, func(id uuid.UUID) uuid.UUID { return id }, nullable)
}

func uuidCondOf[T comparable](col schema.Col[T], f query.UUIDFilter, wrap func(uuid.UUID) T, nullable bool) search.Cond {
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
		cs = append(cs, notCond(col, search.Eq(col, wrap(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, notCond(col, search.Or(anyOf(f.NotIn)...), nullable))
	}
	return search.And(cs...)
}
