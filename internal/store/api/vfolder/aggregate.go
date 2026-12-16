package vfolderstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalAggregate counts the vfolders of the whole table, in total and for each group (a
// superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch, the
// default ready state included, so the count of the total is the total of a search with the
// same filter. One statement reads the total and the groups.
func (s *Store) GlobalAggregate(ctx context.Context, in vfolder.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in vfolder.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: vfolder.AggregateOperation()}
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
	return errcode.NewEntity(vfolder.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// aggregateGroups maps the group fields of a request to the columns. A time field needs an
// interval and a time zone, and any other field takes neither.
func aggregateGroups(in []query.Group[vfolder.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Field.IsTime() != (g.Interval != nil) || g.Field.IsTime() != (g.Timezone != nil) {
			return nil, invalidSearch("a time group takes an interval and a time zone, and any other group takes neither")
		}
		switch g.Field {
		case vfolder.GroupState:
			out[i] = search.TextGroup(schema.VfoldersState)
		case vfolder.GroupDesiredState:
			out[i] = search.TextGroup(schema.VfoldersDesiredState)
		case vfolder.GroupUsageMode:
			out[i] = search.TextGroup(schema.VfoldersUsageMode)
		case vfolder.GroupProjectID:
			out[i] = search.IDGroup(schema.VfoldersProjectID)
		case vfolder.GroupStorageVolumeID:
			out[i] = search.IDGroup(schema.VfoldersStorageVolumeID)
		case vfolder.GroupCreatedAt:
			out[i] = search.TimeGroup(schema.VfoldersCreatedAt, *g.Interval, *g.Timezone)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

// groupKeyIndex returns the index of f in the group list. An order by a key not in the list
// is invalid.
func groupKeyIndex(groups []query.Group[vfolder.GroupField], f vfolder.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

// partField is the group field a key part of an aggregate order names.
func partField(p vfolder.AggregatePart) (vfolder.GroupField, bool) {
	switch p {
	case vfolder.PartState:
		return vfolder.GroupState, true
	case vfolder.PartDesiredState:
		return vfolder.GroupDesiredState, true
	case vfolder.PartUsageMode:
		return vfolder.GroupUsageMode, true
	case vfolder.PartProjectID:
		return vfolder.GroupProjectID, true
	case vfolder.PartStorageVolumeID:
		return vfolder.GroupStorageVolumeID, true
	case vfolder.PartCreatedAt:
		return vfolder.GroupCreatedAt, true
	case vfolder.PartCount:
		return 0, false
	}
	return 0, false
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in vfolder.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		if o.Field == vfolder.PartCount {
			ao.By = query.ByCount
			out[i] = ao
			continue
		}
		field, ok := partField(o.Field)
		if !ok {
			return nil, invalidSearch("unknown order part")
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
