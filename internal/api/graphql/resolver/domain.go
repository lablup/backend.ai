package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// domainTypeName is the GraphQL type name of a domain, the type name of its Relay id.
const domainTypeName = "Domain"

func domainID(id uuid.UUID) entity.DomainID { return entity.NewID[entity.DomainKind](id) }

func domainIDs(ids []uuid.UUID) []entity.DomainID {
	out := make([]entity.DomainID, len(ids))
	for i, id := range ids {
		out[i] = domainID(id)
	}
	return out
}

func domainNode(d domain.Domain) *gen.Domain {
	out := &gen.Domain{
		ID:          compat.EncodeID(domainTypeName, d.ID),
		EntityID:    d.ID.UUID(),
		Name:        string(d.Name),
		Description: d.Description,
		IsDefault:   d.IsDefault,
		State:       gen.DomainState(strings.ToUpper(string(d.State))),
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
	}
	if d.DesiredState != lifecycle.NoRequest {
		s := gen.DomainDesiredState(strings.ToUpper(string(d.DesiredState)))
		out.DesiredState = &s
	}
	return out
}

func domainPayload(res query.Partial[entity.DomainID, domain.Domain]) *gen.PartialBulkDomainPayload {
	out := &gen.PartialBulkDomainPayload{
		Successes: make([]*gen.Domain, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, d := range res.Successes {
		out.Successes = append(out.Successes, domainNode(d))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
}

// domainUpdateInput converts an update input. A name that is nil or left out is omitted;
// a description left out is omitted and one sent as null is cleared.
func domainUpdateInput(in gen.UpdateDomainInput) (domain.UpdateInput, error) {
	var out domain.UpdateInput
	if in.Name != nil {
		name, err := entity.ParseDomainName(*in.Name)
		if err != nil {
			return domain.UpdateInput{}, domainapi.InvalidName(errcode.Update, err)
		}
		out.Name = patch.Set(name)
	}
	if v, ok := in.Description.ValueOK(); ok {
		if v == nil {
			out.Description = patch.Null[string]()
		} else {
			out.Description = patch.Set(*v)
		}
	}
	return out, nil
}

// domainOrders converts the order keys. The input validation guarantees one field per key.
func domainOrders(keys []*gen.DomainOrderBy) []query.Order[domain.OrderField] {
	out := make([]query.Order[domain.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[domain.OrderField]{Field: domain.OrderCreatedAt, Direction: domainDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[domain.OrderField]{Field: domain.OrderUpdatedAt, Direction: domainDirection(*k.UpdatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[domain.OrderField]{Field: domain.OrderName, Direction: domainDirection(*k.Name)})
		}
	}
	return out
}

func domainDirection(d gen.OrderDirection) query.Direction {
	if d == gen.OrderDirectionDesc {
		return query.Desc
	}
	return query.Asc
}

func globalDomainFilter(f gen.AdminDomainFilter) (domain.Filter, error) {
	out, err := baseDomainFilter(gen.DomainFilter{
		Name: f.Name, Description: f.Description, EntityID: f.EntityID, DesiredState: f.DesiredState,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return domain.Filter{}, err
	}
	out.ContainerRegistries = registryRelationFilter(f.ContainerRegistries)
	if out.And, err = nestedDomainFilters(f.And); err != nil {
		return domain.Filter{}, err
	}
	if out.Or, err = nestedDomainFilters(f.Or); err != nil {
		return domain.Filter{}, err
	}
	if out.Not, err = nestedDomainFilters(f.Not); err != nil {
		return domain.Filter{}, err
	}
	return out, nil
}

// nestedDomainFilters converts the list of a nested filter; a nil list is nil.
func nestedDomainFilters(list []*gen.AdminDomainFilter) ([]domain.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]domain.Filter, len(list))
	for i, f := range list {
		c, err := globalDomainFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseDomainFilter(f gen.DomainFilter) (domain.Filter, error) {
	var out domain.Filter
	var err error
	if out.Name, err = domainStringFilter(f.Name); err != nil {
		return out, err
	}
	if out.Description, err = domainStringFilter(f.Description); err != nil {
		return out, err
	}
	out.EntityID = uuidFilter(f.EntityID)
	if s := f.State; s != nil {
		out.State = domainEnumFilter[gen.DomainState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = domainEnumFilter[gen.DomainDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.CreatedAt, out.UpdatedAt = domainTimeFilter(f.CreatedAt), domainTimeFilter(f.UpdatedAt)
	return out, nil
}

// domainEnumFilter converts the operators of a generated enum filter to the filter of the
// domain type D, whose values are the lower case of the GraphQL values.
func domainEnumFilter[G, D ~string](equals, notEquals *G, in, notIn []G) *query.EnumFilter[D] {
	value := func(v G) D { return D(strings.ToLower(string(v))) }
	values := func(vs []G) []D {
		out := make([]D, len(vs))
		for i, v := range vs {
			out[i] = value(v)
		}
		return out
	}
	out := &query.EnumFilter[D]{}
	if equals != nil {
		v := value(*equals)
		out.Equals = &v
	}
	if notEquals != nil {
		v := value(*notEquals)
		out.NotEquals = &v
	}
	if in != nil {
		out.In = values(in)
	}
	if notIn != nil {
		out.NotIn = values(notIn)
	}
	return out
}

func domainTimeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// domainStringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func domainStringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, domainapi.InvalidFilter(domainapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}

// domainNodes is the batch function of the Domain loader: it reads the domains of keys in one
// bulk get and answers one node per key, in the order of keys. A domain that is missing or
// unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) domainNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.DomainID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, domainID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Domains.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Domain, len(res.Successes))
	for _, d := range res.Successes {
		found[d.ID.UUID()] = domainNode(d)
	}
	for i, k := range keys {
		if d, ok := found[k.First]; ok && k.isRow() {
			out[i] = d
		}
	}
	return out, nil
}

// domainRegistryNodes is the batch function of the DomainContainerRegistry loader: one bulk
// read of the pairs of keys, one node per key. A pair that is not related, one with an end the
// caller cannot read, and a key that is not of a pair, is a nil node and no error.
func (r *Resolver) domainRegistryNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	pair := func(k nodeKey) domain.RegistryRelation {
		return domain.RegistryRelation{DomainID: domainID(k.First), RegistryID: entity.NewID[entity.ContainerRegistryNamespaceKind](k.Second)}
	}
	var want []domain.RegistryRelation
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, pair(k))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.DomainRegistries.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[domain.RegistryRelation]*gen.DomainContainerRegistry, len(res.Successes))
	for _, rel := range res.Successes {
		found[rel] = registryNode(rel)
	}
	for i, k := range keys {
		if k.isRow() {
			continue
		}
		if n, ok := found[pair(k)]; ok {
			out[i] = n
		}
	}
	return out, nil
}

func registryNode(rel domain.RegistryRelation) *gen.DomainContainerRegistry {
	return &gen.DomainContainerRegistry{ID: relationPairID(rel), DomainID: rel.DomainID.UUID(), ContainerRegistryID: rel.RegistryID.UUID()}
}

// domainRegistryTypeName is the GraphQL type name of the relation of a domain and a container registry.
const domainRegistryTypeName = "DomainContainerRegistry"

func domainRelations(items []*gen.DomainContainerRegistryPairInput) []domain.RegistryRelation {
	out := make([]domain.RegistryRelation, len(items))
	for i, it := range items {
		out[i] = domain.RegistryRelation{DomainID: domainID(it.DomainID), RegistryID: entity.NewID[entity.ContainerRegistryNamespaceKind](it.ContainerRegistryID)}
	}
	return out
}

func domainRelationFailures(failed []query.Failure[domain.RegistryRelation]) []*gen.DomainContainerRegistryFailure {
	out := make([]*gen.DomainContainerRegistryFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, &gen.DomainContainerRegistryFailure{
			DomainID: f.ID.DomainID.UUID(), ContainerRegistryID: f.ID.RegistryID.UUID(), Message: domainapi.FailureMessage(f.Err),
		})
	}
	return out
}

func relationPairID(r domain.RegistryRelation) string {
	return compat.EncodePairID(domainRegistryTypeName, r.DomainID.UUID(), r.RegistryID.UUID())
}

// domainGroups returns the group fields a request sets, in the fixed order of the fields.
func domainGroups(g *gen.DomainGroupBy) ([]query.Group[domain.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[domain.GroupField]
	for _, e := range []struct {
		field domain.GroupField
		group *gen.EnumGroup
	}{{domain.GroupState, g.State}, {domain.GroupDesiredState, g.DesiredState}} {
		if e.group == nil {
			continue
		}
		if e.group.IncludeEmpty != nil && *e.group.IncludeEmpty {
			return nil, domainapi.InvalidFilter(domainapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[domain.GroupField]{Field: e.field})
	}
	for _, e := range []struct {
		field domain.GroupField
		group *gen.DateTimeGroup
	}{{domain.GroupCreatedAt, g.CreatedAt}, {domain.GroupUpdatedAt, g.UpdatedAt}} {
		if e.group == nil {
			continue
		}
		interval, tz := aggregateInterval(e.group.Interval), e.group.Timezone
		out = append(out, query.Group[domain.GroupField]{Field: e.field, Interval: &interval, Timezone: &tz})
	}
	return out, nil
}

func aggregateInterval(i gen.AggregateInterval) query.Interval {
	switch i {
	case gen.AggregateIntervalHour:
		return query.Hour
	case gen.AggregateIntervalWeek:
		return query.Week
	case gen.AggregateIntervalMonth:
		return query.Month
	case gen.AggregateIntervalDay:
		return query.Day
	}
	return query.Day
}

func domainAggregateOrders(keys []*gen.DomainAggregateOrderBy) []query.Order[domain.AggregatePart] {
	out := make([]query.Order[domain.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part domain.AggregatePart
			dir  *gen.OrderDirection
		}{
			{domain.PartState, k.State}, {domain.PartDesiredState, k.DesiredState},
			{domain.PartCreatedAt, k.CreatedAt}, {domain.PartUpdatedAt, k.UpdatedAt}, {domain.PartCount, k.Count},
			{domain.PartCreatedAtMin, k.CreatedAtMin}, {domain.PartCreatedAtMax, k.CreatedAtMax},
			{domain.PartUpdatedAtMin, k.UpdatedAtMin}, {domain.PartUpdatedAtMax, k.UpdatedAtMax},
			{domain.PartIsDefaultTrueCount, k.IsDefaultTrueCount}, {domain.PartIsDefaultFalseCount, k.IsDefaultFalseCount},
		} {
			if e.dir != nil {
				out = append(out, query.Order[domain.AggregatePart]{Field: e.part, Direction: domainDirection(*e.dir)})
			}
		}
	}
	return out
}

func domainAggregate(groups []query.Group[domain.GroupField], res query.AggregateResult) *gen.DomainAggregate {
	out := &gen.DomainAggregate{Total: aggregateValues(res.Total), Groups: make([]*gen.DomainAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		v := aggregateValues(g.Values)
		out.Groups = append(out.Groups, &gen.DomainAggregateGroup{
			Key: domainGroupKey(groups, g.Keys), Count: v.Count, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, IsDefault: v.IsDefault,
		})
	}
	return out
}

func aggregateValues(v query.AggregateValues) *gen.DomainAggregateValues {
	created, updated := v.Times[domain.MeasureCreatedAt], v.Times[domain.MeasureUpdatedAt]
	isDefault := v.Bools[0]
	return &gen.DomainAggregateValues{
		Count:     v.Count,
		CreatedAt: &gen.AggregateDateTime{Count: created.Count, Min: created.Min, Max: created.Max},
		UpdatedAt: &gen.AggregateDateTime{Count: updated.Count, Min: updated.Min, Max: updated.Max},
		IsDefault: &gen.AggregateBoolean{Count: isDefault.Count, TrueCount: isDefault.TrueCount, FalseCount: isDefault.FalseCount},
	}
}

// domainGroupKey puts the keys of a group on the fields of the request; a field not in the
// request is null.
func domainGroupKey(groups []query.Group[domain.GroupField], keys []query.GroupKey) *gen.DomainGroupKey {
	out := &gen.DomainGroupKey{}
	for i, g := range groups {
		k := keys[i]
		switch g.Field {
		case domain.GroupState:
			if k.Text != nil {
				s := gen.DomainState(strings.ToUpper(*k.Text))
				out.State = &s
			}
		case domain.GroupDesiredState:
			if k.Text != nil {
				s := gen.DomainDesiredState(strings.ToUpper(*k.Text))
				out.DesiredState = &s
			}
		case domain.GroupCreatedAt:
			out.CreatedAt = k.Time
		case domain.GroupUpdatedAt:
			out.UpdatedAt = k.Time
		}
	}
	return out
}
