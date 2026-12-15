package auditlogstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalAggregate counts the records of the whole table that match the filter, in total and for
// each group. The gate is the global READ of the records. The filter needs a createdAt condition.
// One statement reads the total and the groups.
func (s *Store) GlobalAggregate(ctx context.Context, in auditlog.AggregateInput) (query.AggregateResult, error) {
	if err := in.Validate(); err != nil {
		return query.AggregateResult{}, err
	}
	return pipeline.Read(ctx, s.env, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in auditlog.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: auditlog.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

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
		Where: filterCond(r.in.Filter), Groups: groups, Order: order, Limit: r.in.Limit,
	})
}

func aggregateGroups(in []auditlog.Group) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		switch g.Field {
		case auditlog.GroupEntityType:
			out[i] = search.TextGroup(schema.AuditLogsEntityType)
		case auditlog.GroupOperation:
			out[i] = search.TextGroup(schema.AuditLogsOperation)
		case auditlog.GroupStatus:
			out[i] = search.TextGroup(schema.AuditLogsStatus)
		case auditlog.GroupActionName:
			out[i] = search.TextGroup(schema.AuditLogsActionName)
		case auditlog.GroupTriggeredBy:
			out[i] = search.UUIDGroup(schema.AuditLogsTriggeredBy)
		default:
			return nil, invalid("unknown group field")
		}
		if g.WithoutNull {
			out[i] = out[i].WithoutNull()
		}
	}
	return out, nil
}

func invalid(msg string) error {
	return errcode.NewEntity(auditlog.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// groupKeyIndex returns the index of f in the group list. An order by a group key needs its
// field in the list.
func groupKeyIndex(groups []auditlog.Group, f auditlog.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalid("an order by a group key needs the field in groupBy")
}

// aggregateOrder maps the order parts of a request to the order keys of the framework.
func aggregateOrder(in auditlog.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction, By: query.ByKey}
		var field auditlog.GroupField
		switch o.Field {
		case auditlog.PartCount:
			ao.By = query.ByCount
		case auditlog.PartEntityType:
			field = auditlog.GroupEntityType
		case auditlog.PartOperation:
			field = auditlog.GroupOperation
		case auditlog.PartStatus:
			field = auditlog.GroupStatus
		case auditlog.PartActionName:
			field = auditlog.GroupActionName
		case auditlog.PartTriggeredBy:
			field = auditlog.GroupTriggeredBy
		default:
			return nil, invalid("unknown order part")
		}
		if ao.By == query.ByKey {
			idx, err := groupKeyIndex(in.GroupBy, field)
			if err != nil {
				return nil, err
			}
			ao.Index = idx
		}
		out[i] = ao
	}
	return out, nil
}
