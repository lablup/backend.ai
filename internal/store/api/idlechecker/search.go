package idlecheckerstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in idlechecker.SearchInput) (query.Result[idlechecker.IdleChecker], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

func (s *Store) searchQuery(in idlechecker.SearchInput) (search.Query, error) {
	if err := refuseOrders(s.orders, in.Order, errcode.Search); err != nil {
		return search.Query{}, err
	}
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// refuseOrders refuses an order field the map does not offer and says why.
func refuseOrders[F interface {
	comparable
	fmt.Stringer
}](m search.OrderMap[F], in []query.Order[F], op errcode.Operation) error {
	for _, o := range in {
		if _, ok := m[o.Field]; !ok {
			return errcode.NewEntity(idlechecker.Type(), op, errcode.InvalidInput).
				WithMsg(fmt.Sprintf("ordering by %s is not supported until an index exists", o.Field))
		}
	}
	return nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f idlechecker.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(*f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.IdleCheckersName, *f.Name))
	}
	if f.Type != nil {
		cs = append(cs, search.Match(schema.IdleCheckersType, *f.Type))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.IdleCheckersCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.IdleCheckersUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(idlechecker.Type(), *f.Labels))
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

func filterConds(fs []idlechecker.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(f query.UUIDFilter) search.Cond {
	col := schema.IdleCheckersID
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[entity.IdleCheckerKind](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, entity.NewID[entity.IdleCheckerKind](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds(ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(schema.IdleCheckersID, entity.NewID[entity.IdleCheckerKind](id))
	}
	return out
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.IdleCheckersID, schema.IdleCheckersName, schema.IdleCheckersDescription, schema.IdleCheckersType,
		schema.IdleCheckersSettings, schema.IdleCheckersMetricPresetID, schema.IdleCheckersTargetSessionTypes,
		schema.IdleCheckersInitialGracePeriodSeconds, schema.IdleCheckersCreatedAt, schema.IdleCheckersUpdatedAt,
	}
}

// scanner reads a row of idle_checkers.
type scanner struct{}

func (scanner) Scan(r search.Row) (idlechecker.IdleChecker, error) {
	var v idlechecker.IdleChecker
	var raw []byte
	if err := r.Scan(&v.ID, &v.Name, &v.Description, &v.Type, &raw, &v.MetricPresetID, &v.TargetSessionTypes,
		&v.InitialGracePeriodSeconds, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return idlechecker.IdleChecker{}, err
	}
	settings, err := entityext.NewSettings(raw)
	if err != nil {
		return idlechecker.IdleChecker{}, errcode.NewEntity(idlechecker.Type(), errcode.Search, errcode.Internal).Wrap(err)
	}
	v.Settings = settings
	if v.TargetSessionTypes == nil {
		v.TargetSessionTypes = []string{}
	}
	return v, nil
}
