package usagebucketstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch reads one page of the buckets of every resource group by offset, with the
// total. The gate is the global READ of the buckets. A bucket of a deleted resource group,
// domain, project or user is read as well.
func (s *Store) GlobalSearch(ctx context.Context, in usagebucket.SearchInput) (query.Result[usagebucket.Bucket], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in})
}

// ScopedSearch reads one page of the buckets of the resource groups named, with the total. The
// gate is the READ of every resource group; the global READ of the buckets passes as well, so
// the buckets of a deleted resource group are read through it. A caller that passes neither
// gets InvalidInput whether the resource groups exist or not.
func (s *Store) ScopedSearch(ctx context.Context, scopes []entity.ResourceGroupID, in usagebucket.SearchInput) (query.Result[usagebucket.Bucket], error) {
	if err := usagebucket.ValidateScopes(s.kind, scopes); err != nil {
		return query.Result[usagebucket.Bucket]{}, err
	}
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in, scopes: scopes})
}

// searchRead is the read of GlobalSearch, and of ScopedSearch when the scopes are set.
type searchRead struct {
	s      *Store
	in     usagebucket.SearchInput
	scopes []entity.ResourceGroupID
}

func (r searchRead) Requirement() rbac.Requirement {
	if r.scopes == nil {
		return rbac.GlobalRequirement{Op: usagebucket.SearchOperation(r.s.kind)}
	}
	owners := make([]rbac.SingleRequirement, len(r.scopes))
	for i, id := range r.scopes {
		owners[i] = rbac.SingleRequirement{Op: usagebucket.ScopedSearchOperation(r.s.kind), ID: id.Runtime()}
	}
	return rbac.FieldRequirement{Owners: owners, Global: usagebucket.SearchOperation(r.s.kind)}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[usagebucket.Bucket], error) {
	s := r.s
	order := r.in.Order
	if order == nil {
		order = usagebucket.DefaultOrder()
	}
	keys, err := search.Resolve(s.spec, s.order, order)
	if err != nil {
		return query.Result[usagebucket.Bucket]{}, err
	}
	q := search.Query{Where: s.filterCond(r.in.Filter), Order: keys, Page: r.in.Page, Columns: s.searchColumns(), Skip: r.in.Skip}
	var res query.Result[usagebucket.Bucket]
	if r.scopes == nil {
		res, err = s.searcher.Global(ctx, tx, q)
	} else {
		runtime := make([]entity.RuntimeID, len(r.scopes))
		for i, id := range r.scopes {
			runtime[i] = id.Runtime()
		}
		res, err = s.searcher.Scoped(ctx, tx, runtime, q)
	}
	if err != nil {
		return res, err
	}
	return res, s.attachSlots(ctx, tx, res.Items)
}

// searchColumns are the columns scanner reads, in order.
func (s *Store) searchColumns() []schema.AnyCol {
	c := s.cols
	out := []schema.AnyCol{c.id, c.resourceGrp, c.domain}
	if c.project != nil {
		out = append(out, *c.project)
	}
	if c.user != nil {
		out = append(out, *c.user)
	}
	return append(out, c.start, c.end, c.created, c.updated)
}

// scanner reads a row of a usage bucket table.
type scanner struct{ s *Store }

func (sc scanner) Scan(r search.Row) (usagebucket.Bucket, error) {
	var b usagebucket.Bucket
	var err error
	switch sc.s.kind {
	case usagebucket.KindDomain:
		err = r.Scan(&b.ID, &b.ResourceGroupID, &b.DomainID, &b.PeriodStart, &b.PeriodEnd, &b.CreatedAt, &b.UpdatedAt)
	case usagebucket.KindProject:
		b.ProjectID = new(entity.ProjectID)
		err = r.Scan(&b.ID, &b.ResourceGroupID, &b.DomainID, b.ProjectID, &b.PeriodStart, &b.PeriodEnd, &b.CreatedAt, &b.UpdatedAt)
	case usagebucket.KindUser:
		b.ProjectID, b.UserID = new(entity.ProjectID), new(entity.UserID)
		err = r.Scan(&b.ID, &b.ResourceGroupID, &b.DomainID, b.ProjectID, b.UserID, &b.PeriodStart, &b.PeriodEnd, &b.CreatedAt, &b.UpdatedAt)
	}
	if err != nil {
		return usagebucket.Bucket{}, err
	}
	return b, nil
}

// attachSlots reads the slots of the buckets in one query and sets them on the buckets.
func (s *Store) attachSlots(ctx context.Context, tx pgx.Tx, items []usagebucket.Bucket) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, b := range items {
		ids[i] = b.ID
	}
	rows, err := s.slotRows(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, s.kind.Type(), errcode.Read)
	}
	by := make(map[uuid.UUID][]usagebucket.Slot, len(items))
	for _, row := range rows {
		by[row.bucketID] = append(by[row.bucketID], usagebucket.Slot{Name: row.name, Usage: row.usage, Capacity: row.capacity})
	}
	for i := range items {
		items[i].Slots = by[items[i].ID]
	}
	return nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f usagebucket.Filter) search.Cond {
	c := s.cols
	cs := []search.Cond{
		uuidCond(c.id, f.ID, identity),
		uuidCond(c.resourceGrp, f.ResourceGroupID, entity.NewID[entity.ResourceGroupKind]),
		uuidCond(c.domain, f.DomainID, entity.NewID[entity.DomainKind]),
		dateCond(c.start, f.PeriodStart),
		dateCond(c.end, f.PeriodEnd),
	}
	switch {
	case f.ProjectID == nil:
	case c.project == nil:
		cs = append(cs, search.Invalid("the usage bucket has no projectId"))
	default:
		cs = append(cs, uuidCond(*c.project, f.ProjectID, entity.NewID[entity.ProjectKind]))
	}
	switch {
	case f.UserID == nil:
	case c.user == nil:
		cs = append(cs, search.Invalid("the usage bucket has no userId"))
	default:
		cs = append(cs, uuidCond(*c.user, f.UserID, entity.NewID[entity.UserKind]))
	}
	if f.And != nil {
		cs = append(cs, search.And(s.filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(s.filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(s.filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

// filterConds converts the filters of an And, an Or or a Not. A list with no filter and a
// filter with no condition are invalid input, as in the aggregate.
func (s *Store) filterConds(fs []usagebucket.Filter) []search.Cond {
	if len(fs) == 0 {
		return []search.Cond{search.Invalid("a nested filter has no condition")}
	}
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = search.Or(s.filterCond(f))
	}
	return out
}

func identity(v uuid.UUID) uuid.UUID { return v }

// uuidCond turns a UUID filter on a uuid column that is never NULL into a condition. An
// operator list that is empty is invalid input.
func uuidCond[T comparable](col schema.Col[T], f *query.UUIDFilter, wrap func(uuid.UUID) T) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, wrap(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, wrap(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(col, f.In, wrap))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(col, f.NotIn, wrap)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func anyOf[T comparable](col schema.Col[T], vs []uuid.UUID, wrap func(uuid.UUID) T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, wrap(v))
	}
	return search.Or(cs...)
}

// dateCond turns a filter on a date column into a condition. A time is a date at midnight UTC.
func dateCond(col schema.Col[time.Time], f *query.TimeFilter) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	return search.Time(col, *f)
}
