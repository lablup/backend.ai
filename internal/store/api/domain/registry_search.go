package domainstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// RegistryLists is the answer of the list of the relations under several domains: one page
// for each domain the acting user may read, and the domains it may not in Failed.
type RegistryLists = query.Partial[entity.DomainID, domain.RegistryList]

// GlobalSearch searches the relations of domains and container registries of the
// whole table (a superadmin or a monitor, the gate of Store.GlobalSearch). It reads from the standby when the standby replayed the write
// positions of the request (BEP-1094) and records no audit entry. The order is the domain id,
// then the registry id.
func (r *RegistryStore) GlobalSearch(ctx context.Context, in domain.RegistrySearchInput) (query.Result[domain.RegistryRelation], error) {
	return pipeline.Read(ctx, r.s.env, registrySearchRead{s: r.s, in: in})
}

// registrySearchRead is the read of RegistryStore.GlobalSearch.
type registrySearchRead struct {
	s  *Store
	in domain.RegistrySearchInput
}

func (registrySearchRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: domain.SearchRegistriesOperation()}
}

func (registrySearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r registrySearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[domain.RegistryRelation], error) {
	return r.s.registrySearcher.Global(ctx, tx, search.Query{
		Where: registryFilterCond(r.in.Filter), Page: r.in.Page, Columns: registryColumns(), Skip: r.in.Skip,
	})
}

// List reads one page of the relations under each domain of in.Domains in one
// statement: the filter, the page and the skip apply to each domain on its own. The
// permission is asked of each domain (READ), and a domain the acting user may not read is in
// Failed with Forbidden. A relation whose registry the acting user may not read is left out, as
// if it did not exist, before the page is cut. A domain with no relation has an empty page.
// The order is the registry id. It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry.
func (r *RegistryStore) List(ctx context.Context, in domain.RegistryListInput) (RegistryLists, error) {
	return pipeline.ReadNested(ctx, r.s.env, registryListRead{s: r.s, in: in})
}

// registryListRead is the read of RegistryStore.List.
type registryListRead struct {
	s  *Store
	in domain.RegistryListInput
}

func (registryListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: domain.ListRegistriesOperation()}
}

func (registryListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r registryListRead) Parents() []entity.DomainID { return r.in.Domains }

func (r registryListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.DomainID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	only, except := registryNarrowing(r.in.Filter.RegistryID)
	related, err := r.s.q.ListRelatedRegistries(ctx, tx, sqlgen.ListRelatedRegistriesParams{DomainIds: ids, Included: only, Excluded: except})
	if err != nil {
		return nil, db.TranslateError(err, domain.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(related))
	for i, id := range related {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r registryListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.DomainID, readable pipeline.Readable) ([]domain.RegistryList, error) {
	s, in := r.s, r.in
	where, err := s.listCond(in.Filter, readable)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.registrySearcher, tx, search.Partition[domain.RegistryRelation, entity.DomainID]{
		Parents: parents,
		Column:  schema.DomainContainerRegistryRelationsDomainID,
		Query:   search.Query{Where: where, Page: in.Page, Columns: registryColumns(), Skip: in.Skip},
		Key:     func(r domain.RegistryRelation) entity.DomainID { return r.DomainID },
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.RegistryList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[domain.RegistryRelation]{Items: []domain.RegistryRelation{}}
		}
		out[i] = domain.RegistryList{DomainID: p, Page: page}
	}
	return out, nil
}

// listCond is the filter of the list and the condition that keeps the relations whose
// registry the acting user may read.
func (s *Store) listCond(f domain.RegistryFilter, readable pipeline.Readable) (search.Cond, error) {
	where := registryFilterCond(f)
	if readable.All {
		return where, nil
	}
	ids := make([]entity.ContainerRegistryID, 0, len(readable.IDs))
	for _, r := range readable.IDs {
		id, err := entity.As[entity.ContainerRegistryKind](r)
		if err != nil {
			return search.Cond{}, err
		}
		ids = append(ids, id)
	}
	return search.And(where, search.In(schema.DomainContainerRegistryRelationsContainerRegistryID, ids)), nil
}

// registryNarrowing returns the registry ids a registry id filter of the list names, so the
// targets the gate checks are only the candidates the filter can keep: the ids it asks for (empty
// for all) and the ids it excludes, never nil (a nil array is NULL in SQL). The filter still applies in the page statement.
func registryNarrowing(f *query.UUIDFilter) (only, except []uuid.UUID) {
	only, except = []uuid.UUID{}, []uuid.UUID{}
	if f == nil {
		return only, except
	}
	switch {
	case f.Equals != nil:
		only = []uuid.UUID{*f.Equals}
	case len(f.In) > 0:
		only = f.In
	}
	if f.NotEquals != nil {
		except = append(except, *f.NotEquals)
	}
	return only, append(except, f.NotIn...)
}

func registryColumns() []schema.AnyCol {
	return []schema.AnyCol{schema.DomainContainerRegistryRelationsDomainID, schema.DomainContainerRegistryRelationsContainerRegistryID}
}

func scanRegistryRelation(r search.Row) (domain.RegistryRelation, error) {
	var rel domain.RegistryRelation
	err := r.Scan(&rel.DomainID, &rel.RegistryID)
	return rel, err
}

// registryFilterCond turns a filter of the relations into a condition: the conditions that
// are set apply together.
func registryFilterCond(f domain.RegistryFilter) search.Cond {
	var cs []search.Cond
	if f.DomainID != nil {
		cs = append(cs, uuidCond(schema.DomainContainerRegistryRelationsDomainID, *f.DomainID))
	}
	if f.RegistryID != nil {
		cs = append(cs, uuidCond(schema.DomainContainerRegistryRelationsContainerRegistryID, *f.RegistryID))
	}
	if f.And != nil {
		cs = append(cs, search.And(registryFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(registryFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(registryFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func registryFilterConds(fs []domain.RegistryFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = registryFilterCond(f)
	}
	return out
}

// registryRelationCond turns the condition of a domain search on the relations under the
// domain into a condition on the domain: some is an Exists, none its negation, every the
// negation of an Exists of the rows that do not match, so a domain with no relation
// satisfies it, and exists tells whether there is a relation at all. A matching mode with no
// condition, and a filter that sets no mode, are invalid.
func registryRelationCond(r domain.RegistryRelationFilter) search.Cond {
	join := schema.DomainContainerRegistryRelationsDomainID
	child := func(f domain.RegistryFilter) search.Cond {
		if f.IsEmpty() {
			return search.Invalid("some, every and none of a relation filter need at least one condition")
		}
		return registryFilterCond(f)
	}
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, child(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, child(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(child(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.Cond{})
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}
