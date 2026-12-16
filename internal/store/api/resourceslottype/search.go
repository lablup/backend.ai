package resourceslottypestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in resourceslottype.SearchInput) (query.Result[resourceslottype.ResourceSlotType], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// PublicSearch searches the whole table for an account that may read in the public scope. It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) PublicSearch(ctx context.Context, in resourceslottype.SearchInput) (query.Result[resourceslottype.ResourceSlotType], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicSearchRead{s: s, in: in})
}

// publicSearchRead is the read of PublicSearch.
type publicSearchRead struct {
	s  *Store
	in resourceslottype.SearchInput
}

func (r publicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: resourceslottype.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (publicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[resourceslottype.ResourceSlotType], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[resourceslottype.ResourceSlotType]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}

func (s *Store) searchQuery(in resourceslottype.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f resourceslottype.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ResourceSlotTypesID, *f.EntityID))
	}
	if f.SlotName != nil {
		cs = append(cs, search.Match(schema.ResourceSlotTypesSlotName, *f.SlotName))
	}
	if f.SlotType != nil {
		cs = append(cs, kindCond(*f.SlotType))
	}
	if f.DisplayName != nil {
		cs = append(cs, search.Match(schema.ResourceSlotTypesDisplayName, *f.DisplayName))
	}
	if f.Enabled != nil {
		cs = append(cs, search.Eq(schema.ResourceSlotTypesEnabled, *f.Enabled))
	}
	if f.Required != nil {
		cs = append(cs, search.Eq(schema.ResourceSlotTypesRequired, *f.Required))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(resourceslottype.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []resourceslottype.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(col schema.Col[entity.ResourceSlotTypeID], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[entity.ResourceSlotTypeKind](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, entity.NewID[entity.ResourceSlotTypeKind](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds(col schema.Col[entity.ResourceSlotTypeID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[entity.ResourceSlotTypeKind](id))
	}
	return out
}

// kindCond turns an enum filter on the slot type column into a condition.
func kindCond(f query.EnumFilter[resourceslottype.Kind]) search.Cond {
	col := schema.ResourceSlotTypesSlotType
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(kindConds(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(kindConds(f.NotIn)...)))
	}
	if len(cs) == 0 {
		return search.And()
	}
	return search.And(cs...)
}

func kindConds(kinds []resourceslottype.Kind) []search.Cond {
	out := make([]search.Cond, len(kinds))
	for i, k := range kinds {
		out[i] = search.Eq(schema.ResourceSlotTypesSlotType, string(k))
	}
	return out
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ResourceSlotTypesID, schema.ResourceSlotTypesSlotName, schema.ResourceSlotTypesSlotType,
		schema.ResourceSlotTypesRequired, schema.ResourceSlotTypesEnabled, schema.ResourceSlotTypesDisplayName,
		schema.ResourceSlotTypesDescription, schema.ResourceSlotTypesDisplayUnit, schema.ResourceSlotTypesDisplayIcon,
		schema.ResourceSlotTypesNumberFormatBinary, schema.ResourceSlotTypesNumberFormatRoundLength,
		schema.ResourceSlotTypesRank, schema.ResourceSlotTypesCreatedAt, schema.ResourceSlotTypesUpdatedAt,
	}
}

// scanner reads a row of resource_slot_types.
type scanner struct{}

func (scanner) Scan(r search.Row) (resourceslottype.ResourceSlotType, error) {
	var v resourceslottype.ResourceSlotType
	var kind string
	if err := r.Scan(&v.ID, &v.SlotName, &kind, &v.Required, &v.Enabled, &v.DisplayName, &v.Description,
		&v.DisplayUnit, &v.DisplayIcon, &v.NumberFormatBinary, &v.NumberFormatRoundLength, &v.Rank,
		&v.CreatedAt, &v.UpdatedAt); err != nil {
		return resourceslottype.ResourceSlotType{}, err
	}
	v.SlotType = resourceslottype.Kind(kind)
	return v, nil
}

// GlobalAggregate computes the values of the resource slot types of the whole table, in total
// and for each group (a superadmin or a monitor, the gate of GlobalSearch). The filter is that
// of GlobalSearch, so the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in resourceslottype.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in resourceslottype.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourceslottype.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	in := r.in
	groups, err := aggregateGroups(in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where:  filterCond(in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  in.Limit,
	})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(resourceslottype.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

func aggregateGroups(in []query.Group[resourceslottype.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group takes no interval or time zone")
		}
		switch g.Field {
		case resourceslottype.GroupSlotType:
			out[i] = search.TextGroup(schema.ResourceSlotTypesSlotType)
		case resourceslottype.GroupEnabled:
			out[i] = search.BoolGroup(schema.ResourceSlotTypesEnabled)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in resourceslottype.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		switch o.Field {
		case resourceslottype.PartSlotType, resourceslottype.PartEnabled:
			ao.By = query.ByKey
			idx, ok := groupIndex(in.GroupBy, partGroup(o.Field))
			if !ok {
				return nil, invalidSearch("an order by a group key needs the field in groupBy")
			}
			ao.Index = idx
		case resourceslottype.PartCount:
			ao.By = query.ByCount
		default:
			return nil, invalidSearch("unknown order part")
		}
		out[i] = ao
	}
	return out, nil
}

func groupIndex(groups []query.Group[resourceslottype.GroupField], f resourceslottype.GroupField) (int, bool) {
	for i, g := range groups {
		if g.Field == f {
			return i, true
		}
	}
	return 0, false
}

// partGroup is the group field an order by a group key refers to.
func partGroup(p resourceslottype.AggregatePart) resourceslottype.GroupField {
	if p == resourceslottype.PartEnabled {
		return resourceslottype.GroupEnabled
	}
	return resourceslottype.GroupSlotType
}
