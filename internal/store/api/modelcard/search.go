package modelcardstore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in modelcard.SearchInput) (query.Result[modelcard.ModelCard], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the model cards of the domains, projects and users in scopes. The
// caller needs the READ of the model cards in every scope. A domain stands for its projects; a
// user for the cards the user created. A read records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []modelcard.Scope, in modelcard.SearchInput) (query.Result[modelcard.ModelCard], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// ListUnder reads the model cards of one scope, the list field under a parent. The gate is the one
// of ScopedSearch, but a parent the acting user may not read has an empty page, not an error.
// A read records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope modelcard.Scope, in modelcard.SearchInput) (query.Result[modelcard.ModelCard], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: modelcard.ScopedSearchOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, scopedRead{s: s, scopes: []modelcard.Scope{scope}, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []modelcard.Scope
	in     modelcard.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: modelcard.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[modelcard.ModelCard], error) {
	var zero query.Result[modelcard.ModelCard]
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return zero, err
	}
	scopes, err := r.s.expandDomains(ctx, tx, g.Scopes)
	if err != nil {
		return zero, err
	}
	if len(scopes) == 0 {
		return zero, nil
	}
	res, err := r.s.searcher.Scoped(ctx, tx, scopes, q)
	if err != nil {
		return res, err
	}
	if len(res.Items) > 0 {
		if err := r.s.fill(ctx, tx, res.Items); err != nil {
			return zero, err
		}
	}
	return res, nil
}

// expandDomains replaces each domain of scopes with the projects of the domain.
func (s *Store) expandDomains(ctx context.Context, tx pgx.Tx, scopes []entity.RuntimeID) ([]entity.RuntimeID, error) {
	domain := entity.DomainKind{}.Type()
	var domains []uuid.UUID
	out := make([]entity.RuntimeID, 0, len(scopes))
	for _, sc := range scopes {
		if sc.Type == domain {
			domains = append(domains, sc.UUID)
			continue
		}
		out = append(out, sc)
	}
	if len(domains) == 0 {
		return out, nil
	}
	projects, err := s.q.ListProjectsOfDomains(ctx, tx, domains)
	if err != nil {
		return nil, db.TranslateError(err, modelcard.Type(), errcode.Search)
	}
	for _, p := range projects {
		out = append(out, p.Runtime())
	}
	return out, nil
}

func (s *Store) searchQuery(in modelcard.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f modelcard.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(uuidCond(schema.ModelCardsID, *f.EntityID, false))
	}
	if f.ProjectID != nil {
		add(uuidCond(schema.ModelCardsProjectID, *f.ProjectID, false))
	}
	if f.VFolderID != nil {
		add(uuidCond(schema.ModelCardsVfolderID, *f.VFolderID, false))
	}
	if f.CreatorID != nil {
		add(uuidCond(schema.ModelCardsCreatorID, *f.CreatorID, true))
	}
	if f.Name != nil {
		add(search.Match(schema.ModelCardsName, *f.Name))
	}
	for _, t := range []struct {
		col schema.Col[string]
		f   *query.StringFilter
	}{
		{schema.ModelCardsAuthor, f.Author}, {schema.ModelCardsTitle, f.Title}, {schema.ModelCardsModelVersion, f.ModelVersion},
		{schema.ModelCardsTask, f.Task}, {schema.ModelCardsCategory, f.Category}, {schema.ModelCardsArchitecture, f.Architecture},
		{schema.ModelCardsLicense, f.License},
	} {
		if t.f != nil {
			add(search.MatchNullable(t.col, *t.f))
		}
	}
	if f.Framework != nil {
		add(search.ArrayAny(schema.ModelCardsFramework, *f.Framework))
	}
	if f.Label != nil {
		add(search.ArrayAny(schema.ModelCardsLabel, *f.Label))
	}
	if f.AccessLevel != nil {
		add(accessCond(*f.AccessLevel))
	}
	if f.CreatedAt != nil {
		add(search.Time(schema.ModelCardsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		add(search.Time(schema.ModelCardsUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		add(search.Labels(modelcard.Type(), *f.Labels))
	}
	if f.And != nil {
		add(search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []modelcard.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// accessCond turns an access level filter into a condition.
func accessCond(f query.EnumFilter[modelcard.AccessLevel]) search.Cond {
	anyOf := func(vs []modelcard.AccessLevel) []search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = search.Eq(schema.ModelCardsAccessLevel, string(v))
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(schema.ModelCardsAccessLevel, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(schema.ModelCardsAccessLevel, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(anyOf(f.NotIn)...)))
	}
	return search.And(cs...)
}

// uuidCond turns a UUID filter on a typed id column into a condition. The not operators of a
// column that may be NULL match its NULL rows too.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	wrap := entity.NewID[K]
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	anyOf := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, wrap(id))
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, wrap(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, wrap(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, not(search.Or(anyOf(f.NotIn)...)))
	}
	return search.And(cs...)
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ModelCardsID, schema.ModelCardsName, schema.ModelCardsProjectID, schema.ModelCardsVfolderID, schema.ModelCardsCreatorID,
		schema.ModelCardsAuthor, schema.ModelCardsTitle, schema.ModelCardsModelVersion, schema.ModelCardsDescription, schema.ModelCardsTask,
		schema.ModelCardsCategory, schema.ModelCardsArchitecture, schema.ModelCardsFramework, schema.ModelCardsLabel, schema.ModelCardsLicense,
		schema.ModelCardsReadme, schema.ModelCardsAccessLevel, schema.ModelCardsCreatedAt, schema.ModelCardsUpdatedAt,
	}
}

// scanner reads a row of model_cards.
type scanner struct{}

func (scanner) Scan(r search.Row) (modelcard.ModelCard, error) {
	var v modelcard.ModelCard
	var level string
	var created, updated time.Time
	if err := r.Scan(
		&v.ID, &v.Name, &v.ProjectID, &v.VFolderID, &v.CreatorID, &v.Author, &v.Title, &v.ModelVersion, &v.Description, &v.Task,
		&v.Category, &v.Architecture, &v.Framework, &v.Label, &v.License, &v.Readme, &level, &created, &updated,
	); err != nil {
		return modelcard.ModelCard{}, err
	}
	v.AccessLevel = modelcard.AccessLevel(level)
	v.CreatedAt, v.UpdatedAt = created, updated
	return v, nil
}
