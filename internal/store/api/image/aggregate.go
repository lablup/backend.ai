package imagestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalAggregate counts the images of the whole table, in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, the
// default ready state included, so the count of the total is the total of a search with the
// same filter. One statement reads the total and the groups.
func (s *Store) GlobalAggregate(ctx context.Context, in image.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in image.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: image.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	groups, err := aggregateGroups(r.in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where:  r.s.withDefaultState(r.in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  r.in.Limit,
	})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(image.EntityType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// aggregateGroups maps the group fields of a request to the columns. No field of an image is
// cut into time buckets.
func aggregateGroups(in []query.Group[image.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group of images takes no interval and no time zone")
		}
		switch g.Field {
		case image.GroupType:
			out[i] = search.TextGroup(schema.ImagesType)
		case image.GroupArchitecture:
			out[i] = search.TextGroup(schema.ImagesArchitecture)
		case image.GroupNamespaceID:
			out[i] = search.IDGroup(schema.ImagesNamespaceID)
		case image.GroupState:
			out[i] = search.TextGroup(schema.ImagesState)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

// groupKeyIndex returns the index of f in the group list. An order by a key not in the list
// is invalid.
func groupKeyIndex(groups []query.Group[image.GroupField], f image.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in image.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		var field image.GroupField
		switch o.Field {
		case image.PartType:
			field = image.GroupType
		case image.PartArchitecture:
			field = image.GroupArchitecture
		case image.PartNamespaceID:
			field = image.GroupNamespaceID
		case image.PartState:
			field = image.GroupState
		case image.PartCount:
			ao.By = query.ByCount
			out[i] = ao
			continue
		}
		idx, err := groupKeyIndex(in.GroupBy, field)
		if err != nil {
			return nil, err
		}
		ao.By, ao.Index = query.ByKey, idx
		out[i] = ao
	}
	return out, nil
}
