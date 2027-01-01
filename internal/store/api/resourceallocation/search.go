package resourceallocationstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/resourceallocation/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Search reads one page of every resource allocation. The caller needs the global READ of the
// sessions. It reads from the standby when the standby replayed the write positions of the
// request and records no audit entry.
func (s *Store) Search(ctx context.Context, in resourceallocation.SearchInput) (query.Result[resourceallocation.Allocation], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in,
		req: rbac.GlobalRequirement{Op: resourceallocation.SearchOperation()}})
}

// ScopedSearch reads one page of the resource allocations of the sessions named. The caller
// needs the READ of every session, or the global READ.
func (s *Store) ScopedSearch(ctx context.Context, in resourceallocation.ScopedSearchInput) (query.Result[resourceallocation.Allocation], error) {
	if len(in.Sessions) == 0 || len(in.Sessions) > resourceallocation.MaxScopes {
		return query.Result[resourceallocation.Allocation]{}, resourceallocation.Invalid(errcode.Search, "a scoped search names 1 to 100 sessions")
	}
	ids := make([]uuid.UUID, len(in.Sessions))
	owners := make([]rbac.SingleRequirement, len(in.Sessions))
	for i, id := range in.Sessions {
		ids[i] = id.UUID()
		owners[i] = rbac.SingleRequirement{Op: resourceallocation.ScopedSearchOperation(), ID: id.Runtime()}
	}
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in.SearchInput,
		req:   rbac.FieldRequirement{Owners: owners, Global: resourceallocation.SearchOperation()},
		extra: s.subjectsIn(subjectScope{kind: scopeSession, ids: ids})})
}

// SearchOfSession reads one page of the resource allocations of the current kernels of a
// session. The caller needs the READ of the session. A session that does not exist and one the
// caller may not read answer the same invalid input for a caller that is not a superadmin.
func (s *Store) SearchOfSession(ctx context.Context, id entity.SessionID, in resourceallocation.SearchInput) (query.Result[resourceallocation.Allocation], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in,
		req:   rbac.FieldRequirement{Owners: []rbac.SingleRequirement{{Op: resourceallocation.SearchOfSessionOperation(), ID: id.Runtime()}}, Global: resourceallocation.SearchOperation()},
		extra: s.subjectsIn(subjectScope{kind: scopeCurrent, ids: []uuid.UUID{id.UUID()}})})
}

// SearchOfKernel reads one page of the resource allocations of a kernel. The caller needs the
// READ of the session of the kernel. A kernel that does not exist and one the caller may not
// read answer the same invalid input for a caller that is not a superadmin.
func (s *Store) SearchOfKernel(ctx context.Context, id entity.KernelID, in resourceallocation.SearchInput) (query.Result[resourceallocation.Allocation], error) {
	return pipeline.Read(ctx, s.env, kernelRead{searchRead: searchRead{s: s, in: in,
		req:   rbac.FieldOwnerRequirement{Op: resourceallocation.SearchOfKernelOperation()},
		extra: func(context.Context, pgx.Tx) (search.Cond, error) { return search.Eq(kernelIDCol, id), nil }},
		id: id})
}

type searchRead struct {
	s     *Store
	in    resourceallocation.SearchInput
	req   rbac.Requirement
	extra func(context.Context, pgx.Tx) (search.Cond, error)
}

func (r searchRead) Requirement() rbac.Requirement { return r.req }

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[resourceallocation.Allocation], error) {
	var extra search.Cond
	if r.extra != nil {
		c, err := r.extra(ctx, tx)
		if err != nil {
			return query.Result[resourceallocation.Allocation]{}, err
		}
		extra = c
	}
	return r.s.page(ctx, tx, r.in, extra)
}

// kernelRead is the read under one kernel: the owner of the rows is the session of the kernel.
type kernelRead struct {
	searchRead
	id entity.KernelID
}

func (r kernelRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	sid, err := r.s.q.GetKernelSession(ctx, tx, r.id.UUID())
	if err != nil {
		return nil, db.TranslateError(err, resourceallocation.Type(), errcode.Search)
	}
	return []entity.RuntimeID{sid.Runtime()}, nil
}

// subjectsIn is the condition of the rows of the kernels and replicas of the scope.
func (s *Store) subjectsIn(scope subjectScope) func(context.Context, pgx.Tx) (search.Cond, error) {
	return func(ctx context.Context, tx pgx.Tx) (search.Cond, error) {
		return s.subjectCond(ctx, tx, scope)
	}
}

// page reads one page under the condition of the filter and the extra condition, then reads
// the rest of each row.
func (s *Store) page(ctx context.Context, tx pgx.Tx, in resourceallocation.SearchInput, extra search.Cond) (query.Result[resourceallocation.Allocation], error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return query.Result[resourceallocation.Allocation]{}, err
	}
	where, err := s.cond(ctx, tx, in.Filter, true)
	if err != nil {
		return query.Result[resourceallocation.Allocation]{}, err
	}
	ids, err := s.searcher.Global(ctx, tx, search.Query{
		Where: search.And(where, extra), Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{schema.ResourceAllocationsID},
	})
	if err != nil {
		return query.Result[resourceallocation.Allocation]{}, err
	}
	out := query.Result[resourceallocation.Allocation]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	rows, err := s.q.ListAllocationsByID(ctx, tx, ids.Items)
	if err != nil {
		return out, db.TranslateError(err, resourceallocation.Type(), errcode.Search)
	}
	byID := make(map[uuid.UUID]resourceallocation.Allocation, len(rows))
	for _, row := range rows {
		byID[row.ID] = toAllocation(row)
	}
	out.Items = make([]resourceallocation.Allocation, 0, len(ids.Items))
	for _, id := range ids.Items {
		if a, ok := byID[id]; ok {
			out.Items = append(out.Items, a)
		}
	}
	return out, nil
}

func toAllocation(r sqlgen.ListAllocationsByIDRow) resourceallocation.Allocation {
	a := resourceallocation.Allocation{
		ID: entity.NewFieldID[entity.ResourceAllocationKind](r.ID), KernelID: entity.NewFieldID[entity.KernelKind](r.KernelID),
		SlotName: r.SlotName, Requested: r.Requested, Prereserved: r.Prereserved, Reserved: r.Reserved,
		PrereservedAt: timeOf(r.PrereservedAt), ReservedAt: timeOf(r.ReservedAt), UsedAt: timeOf(r.UsedAt), FreedAt: timeOf(r.FreedAt),
	}
	if r.HasUsed {
		a.Used = &r.Used
	}
	if t := timeOf(r.CreatedAt); t != nil {
		a.CreatedAt = *t
	}
	return a
}

func timeOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// cond turns a filter into a condition. The slot name is read into the slot types it selects,
// and the resource group into the kernels of its sessions and the replicas of its deployments,
// before the search. With kernelsOnly, for a search, the replicas are not read.
func (s *Store) cond(ctx context.Context, tx pgx.Tx, f resourceallocation.Filter, kernelsOnly bool) (search.Cond, error) {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, uuidCond(*f.ID, func(id uuid.UUID) search.Cond { return search.Eq(schema.ResourceAllocationsID, id) }))
	}
	if f.KernelID != nil {
		// The null check keeps the row of a replica, which has no kernel, under a negation.
		cs = append(cs, uuidCond(*f.KernelID, func(id uuid.UUID) search.Cond {
			return search.And(search.Not(search.IsNull(kernelIDCol)), search.Eq(kernelIDCol, entity.NewFieldID[entity.KernelKind](id)))
		}))
	}
	if f.ResourceGroupID != nil {
		c, err := s.groupCond(ctx, tx, *f.ResourceGroupID, kernelsOnly)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, c)
	}
	if f.SlotName != nil {
		ids, err := s.slotTypeSearcher.Global(ctx, tx, search.Query{
			Where: search.Match(schema.ResourceSlotTypesSlotName, *f.SlotName), Page: query.Page{Limit: new(slotTypeLimit)},
			Skip: query.Skip{Total: true}, Columns: []schema.AnyCol{schema.ResourceSlotTypesID},
		})
		if err != nil {
			return search.Cond{}, err
		}
		if ids.HasNext {
			return search.Cond{}, resourceallocation.Invalid(errcode.Search, "the slot name filter selects too many slot types")
		}
		cs = append(cs, search.In(schema.ResourceAllocationsResourceSlotTypeID, ids.Items))
	}
	if f.Requested != nil {
		cs = append(cs, search.Numeric(schema.ResourceAllocationsRequested, *f.Requested))
	}
	if f.Used != nil {
		cs = append(cs, search.NumericNullable(schema.ResourceAllocationsUsed, *f.Used))
	}
	if f.FreedAt != nil {
		cs = append(cs, search.TimeNullable(schema.ResourceAllocationsFreedAt, *f.FreedAt))
	}
	for _, sub := range []struct {
		list []resourceallocation.Filter
		mode func(...search.Cond) search.Cond
	}{{f.And, search.And}, {f.Or, search.Or}} {
		if sub.list == nil {
			continue
		}
		c, err := s.conds(ctx, tx, sub.list, kernelsOnly)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, sub.mode(c...))
	}
	if f.Not != nil {
		c, err := s.conds(ctx, tx, f.Not, kernelsOnly)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, search.Not(search.Or(c...)))
	}
	return search.And(cs...), nil
}

func (s *Store) conds(ctx context.Context, tx pgx.Tx, fs []resourceallocation.Filter, kernelsOnly bool) ([]search.Cond, error) {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		c, err := s.cond(ctx, tx, f, kernelsOnly)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// groupCond matches the rows of the kernels of the sessions and of the replicas of the
// deployments in the resource groups the filter names. A negated operator excludes those rows.
func (s *Store) groupCond(ctx context.Context, tx pgx.Tx, f query.UUIDFilter, kernelsOnly bool) (search.Cond, error) {
	var cs []search.Cond
	add := func(ids []uuid.UUID, negate bool) error {
		c, err := s.subjectCond(ctx, tx, subjectScope{kind: scopeGroup, ids: ids, kernelsOnly: kernelsOnly})
		if err != nil {
			return err
		}
		if negate {
			c = search.Not(c)
		}
		cs = append(cs, c)
		return nil
	}
	steps := []struct {
		ids    []uuid.UUID
		set    bool
		negate bool
	}{
		{one(f.Equals), f.Equals != nil, false}, {one(f.NotEquals), f.NotEquals != nil, true},
		{f.In, f.In != nil, false}, {f.NotIn, f.NotIn != nil, true},
	}
	for _, st := range steps {
		if !st.set {
			continue
		}
		if err := add(st.ids, st.negate); err != nil {
			return search.Cond{}, err
		}
	}
	return search.And(cs...), nil
}

func one(id *uuid.UUID) []uuid.UUID {
	if id == nil {
		return nil
	}
	return []uuid.UUID{*id}
}

// subjectScope is the kernels and replicas one condition selects: those of the sessions, users,
// projects, domains or resource groups with the ids (kind), in the resource groups groups when
// they are set.
type subjectScope struct {
	kind   string
	ids    []uuid.UUID
	groups []uuid.UUID
	// kernelsOnly leaves the replicas of the resource groups unread.
	kernelsOnly bool
}

const (
	scopeSession = "session"
	// scopeCurrent is the current kernels of the one session in ids.
	scopeCurrent = "current kernels of a session"
	scopeGroup   = "resource group"
)

// subjectCond reads the kernels and the replicas of the scope and matches their rows. A session
// has no replica.
func (s *Store) subjectCond(ctx context.Context, tx pgx.Tx, scope subjectScope) (search.Cond, error) {
	var kernels, replicas []uuid.UUID
	var err error
	switch scope.kind {
	case scopeSession:
		kernels, err = s.q.KernelIDsOfSessions(ctx, tx, sqlgen.KernelIDsOfSessionsParams{SessionIds: scope.ids, GroupIds: scope.groups})
	case scopeCurrent:
		kernels, err = s.q.CurrentKernelIDsOfSession(ctx, tx, scope.ids[0])
	case scopeUser:
		kernels, err = s.q.KernelIDsOfUsers(ctx, tx, sqlgen.KernelIDsOfUsersParams{UserIds: scope.ids, GroupIds: scope.groups})
		if err == nil {
			replicas, err = s.q.ReplicaIDsOfUsers(ctx, tx, sqlgen.ReplicaIDsOfUsersParams{UserIds: scope.ids, GroupIds: scope.groups})
		}
	case scopeProject:
		kernels, err = s.q.KernelIDsOfProjects(ctx, tx, sqlgen.KernelIDsOfProjectsParams{ProjectIds: scope.ids, GroupIds: scope.groups})
		if err == nil {
			replicas, err = s.q.ReplicaIDsOfProjects(ctx, tx, sqlgen.ReplicaIDsOfProjectsParams{ProjectIds: scope.ids, GroupIds: scope.groups})
		}
	case scopeDomain:
		kernels, err = s.q.KernelIDsOfDomains(ctx, tx, sqlgen.KernelIDsOfDomainsParams{DomainIds: scope.ids, GroupIds: scope.groups})
		if err == nil {
			replicas, err = s.q.ReplicaIDsOfDomains(ctx, tx, sqlgen.ReplicaIDsOfDomainsParams{DomainIds: scope.ids, GroupIds: scope.groups})
		}
	default:
		kernels, err = s.q.KernelIDsOfResourceGroups(ctx, tx, scope.ids)
		if err == nil && !scope.kernelsOnly {
			replicas, err = s.q.ReplicaIDsOfResourceGroups(ctx, tx, scope.ids)
		}
	}
	if err != nil {
		return search.Cond{}, db.TranslateError(err, resourceallocation.Type(), errcode.Search)
	}
	typedKernels := make([]entity.KernelID, len(kernels))
	for i, k := range kernels {
		typedKernels[i] = entity.NewFieldID[entity.KernelKind](k)
	}
	typedReplicas := make([]deployment.ReplicaID, len(replicas))
	for i, r := range replicas {
		typedReplicas[i] = entity.NewID[deployment.ReplicaKind](r)
	}
	// A row has one of the two columns. The null checks make the condition false, not unknown,
	// for a row of neither list, so its negation matches the row.
	return search.Or(
		search.And(search.Not(search.IsNull(kernelIDCol)), search.In(kernelIDCol, typedKernels)),
		search.And(search.Not(search.IsNull(replicaIDCol)), search.In(replicaIDCol, typedReplicas)),
	), nil
}

func uuidCond(f query.UUIDFilter, eq func(uuid.UUID) search.Cond) search.Cond {
	many := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = eq(id)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(many(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(many(f.NotIn)...)))
	}
	return search.And(cs...)
}
