package retentionpolicystore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the policies of the whole table. The gate is the global READ. It reads
// from the standby when the standby replayed the write positions of the request (BEP-1094)
// and records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in retentionpolicy.SearchInput) (query.Result[retentionpolicy.Policy], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f retentionpolicy.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.RetentionPoliciesID, *f.EntityID))
	}
	if f.Category != nil {
		cs = append(cs, enumCond(schema.RetentionPoliciesCategory, f.Category))
	}
	if f.Enabled != nil {
		cs = append(cs, search.Eq(schema.RetentionPoliciesEnabled, *f.Enabled))
	}
	if f.LastSweptAt != nil {
		cs = append(cs, search.TimeNullable(schema.RetentionPoliciesLastSweptAt, *f.LastSweptAt))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.RetentionPoliciesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.RetentionPoliciesUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(retentionpolicy.Type(), *f.Labels))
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

func filterConds(fs []retentionpolicy.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// enumCond turns an enum filter on col into a condition. A filter with no operator is rejected.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(enumAnyOf(col, f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(col schema.Col[entity.RetentionPolicyID], f query.UUIDFilter) search.Cond {
	id := entity.NewID[entity.RetentionPolicyKind]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds(col schema.Col[entity.RetentionPolicyID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[entity.RetentionPolicyKind](id))
	}
	return out
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RetentionPoliciesID, schema.RetentionPoliciesCategory, schema.RetentionPoliciesRetentionPeriod,
		schema.RetentionPoliciesEnabled, schema.RetentionPoliciesLastSweptAt,
		schema.RetentionPoliciesCreatedAt, schema.RetentionPoliciesUpdatedAt,
	}
}

// scanner reads a row of retention_policies.
type scanner struct{}

func (scanner) Scan(r search.Row) (retentionpolicy.Policy, error) {
	var (
		p        retentionpolicy.Policy
		category string
		period   pgtype.Interval
		swept    *time.Time
	)
	if err := r.Scan(&p.ID, &category, &period, &p.Enabled, &swept, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return retentionpolicy.Policy{}, err
	}
	p.Category, p.RetentionPeriodDays, p.LastSweptAt = retentionpolicy.Category(category), days(period), swept
	return p, nil
}
