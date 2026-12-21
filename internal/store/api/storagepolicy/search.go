package storagepolicystore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in storagepolicy.SearchInput) (query.Result[storagepolicy.StoragePolicy], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the storage policies that the users, projects and domains named in
// scopes use: the policy of the scope itself and the policies of its storage group
// assignments. The permission is asked of each scope (the bit for the storage policy type in
// the scope), and one refused scope refuses the whole request. It reads from the standby when
// the standby replayed the write positions of the request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []entity.RuntimeID, in storagepolicy.SearchInput) (query.Result[storagepolicy.StoragePolicy], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, scopes: scopes, in: in})
}

// scopedSearchRead is the read of ScopedSearch.
type scopedSearchRead struct {
	s      *Store
	scopes []entity.RuntimeID
	in     storagepolicy.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: storagepolicy.ScopedSearchOperation(), Scopes: r.scopes}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[storagepolicy.StoragePolicy], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[storagepolicy.StoragePolicy]{}, err
	}
	scoped, err := scopeCond(g.Scopes)
	if err != nil {
		return query.Result[storagepolicy.StoragePolicy]{}, err
	}
	q.Where = search.And(q.Where, scoped)
	return r.s.searcher.Global(ctx, tx, q)
}

// scopeCond is the condition that keeps the policies a user, a project or a domain of scopes
// uses.
func scopeCond(scopes []entity.RuntimeID) (search.Cond, error) {
	var users []entity.UserID
	var projects []entity.ProjectID
	var domains []entity.DomainID
	for _, sc := range scopes {
		switch sc.Type {
		case entity.UserKind{}.Type():
			id, err := entity.As[entity.UserKind](sc)
			if err != nil {
				return search.Cond{}, err
			}
			users = append(users, id)
		case entity.ProjectKind{}.Type():
			id, err := entity.As[entity.ProjectKind](sc)
			if err != nil {
				return search.Cond{}, err
			}
			projects = append(projects, id)
		case entity.DomainKind{}.Type():
			id, err := entity.As[entity.DomainKind](sc)
			if err != nil {
				return search.Cond{}, err
			}
			domains = append(domains, id)
		default:
			return search.Cond{}, errcode.NewEntity(storagepolicy.Type(), errcode.Search, errcode.InvalidInput).
				WithMsg("a scope is a user, a project or a domain")
		}
	}
	var cs []search.Cond
	if len(users) > 0 {
		cs = append(cs,
			search.Exists(schema.UsersStoragePolicyID, search.In(schema.UsersID, users)),
			search.Exists(schema.UserStorageGroupAssignmentsStoragePolicyID, search.In(schema.UserStorageGroupAssignmentsUserID, users)))
	}
	if len(projects) > 0 {
		cs = append(cs,
			search.Exists(schema.ProjectsStoragePolicyID, search.In(schema.ProjectsID, projects)),
			search.Exists(schema.ProjectStorageGroupAssignmentsStoragePolicyID, search.In(schema.ProjectStorageGroupAssignmentsProjectID, projects)))
	}
	if len(domains) > 0 {
		cs = append(cs,
			search.Exists(schema.DomainsStoragePolicyID, search.In(schema.DomainsID, domains)),
			search.Exists(schema.DomainStorageGroupAssignmentsStoragePolicyID, search.In(schema.DomainStorageGroupAssignmentsDomainID, domains)))
	}
	return search.Or(cs...), nil
}

func (s *Store) searchQuery(in storagepolicy.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f storagepolicy.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.StoragePoliciesID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.StoragePoliciesName, *f.Name))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.StoragePoliciesCreatedAt, *f.CreatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(storagepolicy.Type(), *f.Labels))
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

func filterConds(fs []storagepolicy.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(col schema.Col[entity.StoragePolicyID], f query.UUIDFilter) search.Cond {
	id := entity.NewID[entity.StoragePolicyKind]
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

func uuidConds(col schema.Col[entity.StoragePolicyID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[entity.StoragePolicyKind](id))
	}
	return out
}

// GlobalAggregate counts the storage policies of the whole table that match the filter (a
// superadmin or a monitor, the gate of GlobalSearch), so the count is the total of a search
// with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in storagepolicy.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in storagepolicy.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: storagepolicy.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{Where: filterCond(r.in.Filter)})
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.StoragePoliciesID, schema.StoragePoliciesName, schema.StoragePoliciesMaxVfolderCount,
		schema.StoragePoliciesMaxQuotaScopeSize, schema.StoragePoliciesPermissions,
		schema.StoragePoliciesIsUserDefault, schema.StoragePoliciesIsProjectDefault,
		schema.StoragePoliciesCreatedAt, schema.StoragePoliciesUpdatedAt,
	}
}

// scanner reads a row of storage_policies.
type scanner struct{}

func (scanner) Scan(r search.Row) (storagepolicy.StoragePolicy, error) {
	var v storagepolicy.StoragePolicy
	var count *int32
	var perms []string
	if err := r.Scan(&v.ID, &v.Name, &count, &v.MaxQuotaScopeSize, &perms, &v.IsUserDefault, &v.IsProjectDefault, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return storagepolicy.StoragePolicy{}, err
	}
	if count != nil {
		n := int(*count)
		v.MaxVfolderCount = &n
	}
	v.Permissions = permissions(perms)
	return v, nil
}
