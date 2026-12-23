package resourcepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the resource policies of the whole table, with their slot limits. The
// gate is the global READ. It reads from the standby when the standby replayed the write
// positions of the request (BEP-1094) and records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in resourcepolicy.SearchInput) (query.Result[resourcepolicy.ResourcePolicy], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the resource policies of the users, projects and domains of scopes,
// with their slot limits. The permission is asked of each scope (READ on the resource policy
// type), and one refused scope refuses the whole request. It reads from the standby when the
// standby replayed the write positions of the request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []resourcepolicy.Scope, in resourcepolicy.SearchInput) (query.Result[resourcepolicy.ResourcePolicy], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []resourcepolicy.Scope
	in     resourcepolicy.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: resourcepolicy.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[resourcepolicy.ResourcePolicy], error) {
	lim, err := r.s.relatedLimitOf(ctx, tx, r.in.Filter, g.Scopes)
	if err != nil {
		return query.Result[resourcepolicy.ResourcePolicy]{}, err
	}
	q, err := r.s.searchQuery(r.in, lim)
	if err != nil {
		return query.Result[resourcepolicy.ResourcePolicy]{}, err
	}
	res, err := r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
	if err != nil {
		return query.Result[resourcepolicy.ResourcePolicy]{}, err
	}
	if err := r.s.fillSlots(ctx, tx, res.Items, errcode.Search); err != nil {
		return query.Result[resourcepolicy.ResourcePolicy]{}, err
	}
	return res, nil
}

func (s *Store) searchQuery(in resourcepolicy.SearchInput, lim *relatedLimit) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter, lim), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// newFilters declares the filter of the resource policies. lim limits the rows the relation
// filters see, so a request builds its own declaration.
func newFilters(lim *relatedLimit) search.FilterSpec[resourcepolicy.Filter] {
	type F = resourcepolicy.Filter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(schema.ResourcePoliciesID, func(f F) *query.UUIDFilter { return f.EntityID }),
			search.StringField(schema.ResourcePoliciesName, func(f F) *query.StringFilter { return f.Name }),
			search.TimeField(schema.ResourcePoliciesCreatedAt, func(f F) *query.TimeFilter { return f.CreatedAt }),
			intField(schema.ResourcePoliciesMaxConcurrentSessions, func(f F) *query.IntFilter { return f.MaxConcurrentSessions }),
			intField(schema.ResourcePoliciesMaxConcurrentSftpSessions, func(f F) *query.IntFilter { return f.MaxConcurrentSftpSessions }),
			intField(schema.ResourcePoliciesMaxContainersPerSession, func(f F) *query.IntFilter { return f.MaxContainersPerSession }),
			intField(schema.ResourcePoliciesMaxPendingSessionCount, func(f F) *query.IntFilter { return f.MaxPendingSessionCount }),
			intField(schema.ResourcePoliciesMaxTier, func(f F) *query.IntFilter { return f.MaxTier }),
			intField(schema.ResourcePoliciesContainerUidMin, func(f F) *query.IntFilter { return f.ContainerUidMin }),
			intField(schema.ResourcePoliciesContainerUidMax, func(f F) *query.IntFilter { return f.ContainerUidMax }),
			intField(schema.ResourcePoliciesMaxSessionCountPerModelSession, func(f F) *query.IntFilter { return f.MaxSessionCountPerModelSession }),
			intField(schema.ResourcePoliciesMaxCustomizedImageCount, func(f F) *query.IntFilter { return f.MaxCustomizedImageCount }),
			intField(schema.ResourcePoliciesMaxConcurrentLogins, func(f F) *query.IntFilter { return f.MaxConcurrentLogins }),
			intField(schema.ResourcePoliciesMaxNetworkCount, func(f F) *query.IntFilter { return f.MaxNetworkCount }),
			func(f F) search.Cond {
				if f.AllowSudo == nil {
					return search.Cond{}
				}
				return search.Eq(schema.ResourcePoliciesAllowSudo, *f.AllowSudo)
			},
			search.LabelsField(resourcepolicy.Type(), func(f F) *query.EntityLabelRelationFilter { return f.Labels }),
			func(f F) search.Cond {
				if f.Users == nil {
					return search.Cond{}
				}
				return usersRelation(lim.usersOf(), *f.Users)
			},
			func(f F) search.Cond {
				if f.Projects == nil {
					return search.Cond{}
				}
				return projectsRelation(lim.projectsOf(), *f.Projects)
			},
			func(f F) search.Cond {
				if f.Domains == nil {
					return search.Cond{}
				}
				return domainsRelation(lim.domainsOf(), *f.Domains)
			},
		},
		Nested: func(f F) search.Nested[F] {
			return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// intField is the field of an integer filter on a column that may be NULL.
func intField(col schema.Col[int32], get func(resourcepolicy.Filter) *query.IntFilter) search.Field[resourcepolicy.Filter] {
	return func(f resourcepolicy.Filter) search.Cond {
		v := get(f)
		if v == nil {
			return search.Cond{}
		}
		return search.IntNullable(col, *v)
	}
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f resourcepolicy.Filter, lim *relatedLimit) search.Cond {
	return newFilters(lim).Cond(f)
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ResourcePoliciesID, schema.ResourcePoliciesName, schema.ResourcePoliciesDefaultForUnspecified,
		schema.ResourcePoliciesIsUserDefault, schema.ResourcePoliciesIsProjectDefault,
		schema.ResourcePoliciesHasPendingResourceLimit, schema.ResourcePoliciesMaxConcurrentSessions,
		schema.ResourcePoliciesMaxConcurrentSftpSessions, schema.ResourcePoliciesMaxContainersPerSession,
		schema.ResourcePoliciesMaxPendingSessionCount, schema.ResourcePoliciesMaxTier, schema.ResourcePoliciesAllowSudo,
		schema.ResourcePoliciesContainerUidMin, schema.ResourcePoliciesContainerUidMax,
		schema.ResourcePoliciesMaxSessionCountPerModelSession, schema.ResourcePoliciesMaxCustomizedImageCount,
		schema.ResourcePoliciesMaxConcurrentLogins, schema.ResourcePoliciesMaxNetworkCount,
		schema.ResourcePoliciesCreatedAt, schema.ResourcePoliciesUpdatedAt,
	}
}

// scanner reads a row of resource_policies. The slot limits come from fillSlots.
type scanner struct{}

func (scanner) Scan(r search.Row) (resourcepolicy.ResourcePolicy, error) {
	var (
		v       resourcepolicy.ResourcePolicy
		mode    string
		pending bool
		ints    [11]pgtype.Int4
		sudo    pgtype.Bool
	)
	if err := r.Scan(&v.ID, &v.Name, &mode, &v.IsUserDefault, &v.IsProjectDefault, &pending, &ints[0], &ints[1], &ints[2], &ints[3], &ints[4], &sudo,
		&ints[5], &ints[6], &ints[7], &ints[8], &ints[9], &ints[10], &v.CreatedAt, &v.UpdatedAt); err != nil {
		return resourcepolicy.ResourcePolicy{}, err
	}
	v.DefaultForUnspecified = resourcepolicy.DefaultForUnspecified(mode)
	v.TotalResourceSlots = []resourcepolicy.Limit{}
	if pending {
		v.MaxPendingSessionResourceSlots = []resourcepolicy.Limit{}
	}
	v.MaxConcurrentSessions, v.MaxConcurrentSftpSessions, v.MaxContainersPerSession = intOf(ints[0]), intOf(ints[1]), intOf(ints[2])
	v.MaxPendingSessionCount, v.MaxTier = intOf(ints[3]), intOf(ints[4])
	v.ContainerUidMin, v.ContainerUidMax = intOf(ints[5]), intOf(ints[6])
	v.MaxSessionCountPerModelSession, v.MaxCustomizedImageCount = intOf(ints[7]), intOf(ints[8])
	v.MaxConcurrentLogins, v.MaxNetworkCount = intOf(ints[9]), intOf(ints[10])
	if sudo.Valid {
		b := sudo.Bool
		v.AllowSudo = &b
	}
	return v, nil
}

// GlobalAggregate counts the resource policies of the whole table that match the filter (a
// superadmin or a monitor, the gate of GlobalSearch), so the count is the total of a search with
// the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in resourcepolicy.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in resourcepolicy.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourcepolicy.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{Where: filterCond(r.in.Filter, nil)})
}
