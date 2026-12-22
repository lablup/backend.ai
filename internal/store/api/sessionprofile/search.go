package sessionprofilestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the session profiles of the whole table (a superadmin or a monitor).
// It reads from the standby when the standby replayed the write positions of the request
// (BEP-1094). A read records no audit entry. The resources and the mounts of the page are
// read by profileRows.Fill.
func (s *Store) GlobalSearch(ctx context.Context, in sessionprofile.SearchInput) (query.Result[sessionprofile.Profile], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the profiles that the users, the projects and the domains of the scope
// point at. The permission is asked of each scope (the bit for the session profile type in
// the scope), and one refused scope refuses the whole request. It reads from the standby
// when the standby replayed the write positions of the request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, in sessionprofile.ScopedSearchInput) (query.Result[sessionprofile.Profile], error) {
	if err := in.Scope.Validate(); err != nil {
		return query.Result[sessionprofile.Profile]{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, in: in})
}

// scopedSearchRead is the read of ScopedSearch.
type scopedSearchRead struct {
	s  *Store
	in sessionprofile.ScopedSearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: sessionprofile.ScopedSearchOperation(), Scopes: scopeIDs(r.in.Scope)}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[sessionprofile.Profile], error) {
	q, err := r.s.searchQuery(r.in.SearchInput)
	if err != nil {
		return query.Result[sessionprofile.Profile]{}, err
	}
	res, err := r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
	if err != nil {
		return query.Result[sessionprofile.Profile]{}, err
	}
	if len(res.Items) > 0 {
		if err := r.s.rows.Fill(ctx, tx, res.Items); err != nil {
			return query.Result[sessionprofile.Profile]{}, err
		}
	}
	return res, nil
}

func scopeIDs(s sessionprofile.Scope) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(s.UserIDs)+len(s.ProjectIDs)+len(s.DomainIDs))
	for _, id := range s.UserIDs {
		out = append(out, entity.NewID[entity.UserKind](id).Runtime())
	}
	for _, id := range s.ProjectIDs {
		out = append(out, entity.NewID[entity.ProjectKind](id).Runtime())
	}
	for _, id := range s.DomainIDs {
		out = append(out, entity.NewID[entity.DomainKind](id).Runtime())
	}
	return out
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f sessionprofile.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.SessionProfilesID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.SessionProfilesName, *f.Name))
	}
	if f.ContainerUID != nil {
		cs = append(cs, search.IntNullable(schema.SessionProfilesContainerUid, *f.ContainerUID))
	}
	if f.UseSudo != nil {
		cs = append(cs, search.Eq(schema.SessionProfilesUseSudo, *f.UseSudo))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.SessionProfilesCreatedAt, *f.CreatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(sessionprofile.Type(), *f.Labels))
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

func filterConds(fs []sessionprofile.Filter) []search.Cond {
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

// GlobalAggregate counts the session profiles of the whole table that match the filter (a
// superadmin or a monitor, the gate of GlobalSearch). The count is the total of a search with
// the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in sessionprofile.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in sessionprofile.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: sessionprofile.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{Where: filterCond(r.in.Filter)})
}
