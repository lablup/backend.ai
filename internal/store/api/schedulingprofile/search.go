package schedulingprofilestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the scheduling profiles of the whole table (a superadmin or a
// monitor). It reads from the standby when the standby replayed the write positions of the
// request (BEP-1094). A read records no audit entry. The weights of the page are read by
// profileRows.Fill.
func (s *Store) GlobalSearch(ctx context.Context, in schedulingprofile.SearchInput) (query.Result[schedulingprofile.Profile], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f schedulingprofile.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.SchedulingProfilesID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.SchedulingProfilesName, *f.Name))
	}
	if f.Scheduler != nil {
		cs = append(cs, search.Match(schema.SchedulingProfilesScheduler, *f.Scheduler))
	}
	if f.AgentSelector != nil {
		cs = append(cs, search.Match(schema.SchedulingProfilesAgentSelector, *f.AgentSelector))
	}
	if f.PreemptionEnabled != nil {
		cs = append(cs, search.Eq(schema.SchedulingProfilesPreemptionEnabled, *f.PreemptionEnabled))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.SchedulingProfilesCreatedAt, *f.CreatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(schedulingprofile.Type(), *f.Labels))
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

func filterConds(fs []schedulingprofile.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[K](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, entity.NewID[K](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[K](id))
	}
	return out
}

// GlobalAggregate computes the scheduling profiles of the whole table in total and for each
// group (a superadmin or a monitor, the gate of GlobalSearch). The filter is that of
// GlobalSearch, so the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in schedulingprofile.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in schedulingprofile.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: schedulingprofile.AggregateOperation()}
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
		Where:  filterCond(r.in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  r.in.Limit,
	})
}

func aggregateGroups(in []query.Group[schedulingprofile.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group of a scheduling profile takes no interval or time zone")
		}
		switch g.Field {
		case schedulingprofile.GroupScheduler:
			out[i] = search.TextGroup(schema.SchedulingProfilesScheduler)
		case schedulingprofile.GroupAgentSelector:
			out[i] = search.TextGroup(schema.SchedulingProfilesAgentSelector)
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

func aggregateOrder(in schedulingprofile.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		switch o.Field {
		case schedulingprofile.PartScheduler:
			idx, err := groupKeyIndex(in.GroupBy, schedulingprofile.GroupScheduler)
			if err != nil {
				return nil, err
			}
			ao.By, ao.Index = query.ByKey, idx
		case schedulingprofile.PartAgentSelector:
			idx, err := groupKeyIndex(in.GroupBy, schedulingprofile.GroupAgentSelector)
			if err != nil {
				return nil, err
			}
			ao.By, ao.Index = query.ByKey, idx
		case schedulingprofile.PartCount:
			ao.By = query.ByCount
		default:
			return nil, invalidSearch("unknown order part")
		}
		out[i] = ao
	}
	return out, nil
}

func groupKeyIndex(groups []query.Group[schedulingprofile.GroupField], f schedulingprofile.GroupField) (int, error) {
	for i, g := range groups {
		if g.Field == f {
			return i, nil
		}
	}
	return 0, invalidSearch("an order by a group key needs the field in groupBy")
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(schedulingprofile.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
