package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// entityLabelTypeName is the GraphQL type name of a label, the type name of its Relay id.
const entityLabelTypeName = "EntityLabel"

func entityLabelID(id uuid.UUID) entity.EntityLabelID {
	return entity.NewFieldID[entity.EntityLabelKind](id)
}

func entityLabelNode(l entitylabel.Label) *gen.EntityLabel {
	return &gen.EntityLabel{
		ID:         compat.EncodeRelayID(entityLabelTypeName, l.ID.UUID()),
		FieldID:    l.ID.UUID(),
		EntityType: string(l.Owner.Type),
		EntityID:   l.Owner.UUID,
		Key:        l.Key,
		Value:      l.Value,
		CreatedAt:  l.CreatedAt,
		UpdatedAt:  l.UpdatedAt,
	}
}

func entityLabelPage(res query.Result[entitylabel.Label]) *gen.EntityLabelPage {
	out := &gen.EntityLabelPage{Items: make([]*gen.EntityLabel, 0, len(res.Items)), TotalCount: res.Total}
	for _, l := range res.Items {
		out.Items = append(out.Items, entityLabelNode(l))
	}
	return out
}

func entityLabelSetInput(t *gen.EntityLabelTargetInput, key, value string) entitylabel.SetInput {
	return entitylabel.SetInput{Target: entity.RuntimeID{Type: entity.Type(t.Type), UUID: t.ID}, Key: key, Value: value}
}

func entityLabelOrders(keys []*gen.EntityLabelOrderBy) []query.Order[entitylabel.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[entitylabel.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.Key != nil:
			out = append(out, query.Order[entitylabel.OrderField]{Field: entitylabel.OrderKey, Direction: orderDirection(*k.Key)})
		case k.Value != nil:
			out = append(out, query.Order[entitylabel.OrderField]{Field: entitylabel.OrderValue, Direction: orderDirection(*k.Value)})
		case k.CreatedAt != nil:
			out = append(out, query.Order[entitylabel.OrderField]{Field: entitylabel.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

func entityLabelScopedFilter(f gen.ScopedEntityLabelFilter) (entitylabel.ScopedFilter, error) {
	base := entityLabelFilter(&gen.EntityLabelFilter{
		Key: f.Key, Value: f.Value, EntityType: f.EntityType, EntityID: f.EntityID, FieldID: f.FieldID,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out := entitylabel.ScopedFilter{EntityLabelFilter: *base}
	var err error
	if out.And, err = entityLabelNestedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = entityLabelNestedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = entityLabelNestedFilters(f.Not)
	return out, err
}

func entityLabelNestedFilters(list []*gen.ScopedEntityLabelFilter) ([]entitylabel.ScopedFilter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]entitylabel.ScopedFilter, len(list))
	for i, f := range list {
		c, err := entityLabelScopedFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// entityLabelNodes is the batch function of the EntityLabel loader: it reads the labels of keys
// in one bulk get and answers one node per key, in the order of keys. One that is missing or
// unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) entityLabelNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.EntityLabelID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, entityLabelID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.EntityLabels.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.EntityLabel, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = entityLabelNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// entityLabelArgs are the arguments of an `entityLabels` field and what the request selects.
// Type is in the name of the arguments, so one read has the owners of one entity type.
type entityLabelArgs struct {
	Filter query.EntityLabelFilter
	Order  []query.Order[entitylabel.OrderField]
	Page   query.Page
	Skip   query.Skip
}

// entityLabelListLoader is the listLoader of the `entityLabels` field of every entity.
type entityLabelListLoader = listLoader[entity.RuntimeID, entityLabelArgs, *gen.EntityLabelPage]

// newEntityLabelListLoader returns the loader of the `entityLabels` field of every entity.
func newEntityLabelListLoader(r *Resolver, opts ...dataloadgen.Option) *entityLabelListLoader {
	return newListLoader(r.entityLabelLists, opts...)
}

// entityLabelLists reads the page of the labels of each owner, one list for the owners.
func (r *Resolver) entityLabelLists(ctx context.Context, owners []entity.RuntimeID, args entityLabelArgs) (listPages[entity.RuntimeID, *gen.EntityLabelPage], error) {
	in := entitylabel.ListInput{Owners: owners, Filter: args.Filter, Order: args.Order, Page: args.Page, Skip: args.Skip}
	res, err := r.EntityLabels.List(ctx, in)
	if err != nil {
		return listPages[entity.RuntimeID, *gen.EntityLabelPage]{}, err
	}
	pages := make(map[entity.RuntimeID]*gen.EntityLabelPage, len(res.Successes))
	for _, list := range res.Successes {
		pages[list.Owner] = entityLabelPage(list.Page)
	}
	failed := make(map[entity.RuntimeID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.Runtime()] = f.Err
	}
	return listPages[entity.RuntimeID, *gen.EntityLabelPage]{Pages: pages, Failed: failed}, nil
}

// entityLabelPageOf returns the page of the labels of the entity of the type owner, through
// the loader of the request.
func entityLabelPageOf(ctx context.Context, l *entityLabelListLoader, owner entity.RuntimeID, filter *gen.EntityLabelFilter, orderBy []*gen.EntityLabelOrderBy, limit, offset *int, skip query.Skip) (*gen.EntityLabelPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	name, err := argsName(struct {
		Type    entity.Type
		Filter  *gen.EntityLabelFilter
		OrderBy []*gen.EntityLabelOrderBy
		Limit   *int
		Offset  *int
		Skip    query.Skip
	}{owner.Type, filter, orderBy, limit, offset, skip})
	if err != nil {
		return nil, err
	}
	args := entityLabelArgs{Page: page, Skip: skip, Order: entityLabelOrders(orderBy)}
	if filter != nil {
		args.Filter = *entityLabelFilter(filter)
	}
	return l.load(ctx, owner, name, args)
}

// entityLabelsOf is the resolver of the `entityLabels` field of the entity of the type typ
// with the id id.
func (r *Resolver) entityLabelsOf(ctx context.Context, typ entity.Type, id uuid.UUID, filter *gen.EntityLabelFilter, orderBy []*gen.EntityLabelOrderBy, limit, offset *int) (*gen.EntityLabelPage, error) {
	return entityLabelPageOf(ctx, r.loadersOf(ctx).labels, entity.RuntimeID{Type: typ, UUID: id}, filter, orderBy, limit, offset, pageSkip(ctx))
}
