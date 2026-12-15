package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// registryArgs are the arguments of a `Domain.containerRegistries` field and what the
// request selects from its page.
type registryArgs struct {
	Filter domain.RegistryFilter
	Page   query.Page
	Skip   query.Skip
}

// registryListLoader is the listLoader of `Domain.containerRegistries`.
type registryListLoader = listLoader[uuid.UUID, registryArgs, *gen.DomainContainerRegistryPage]

// newRegistryListLoader returns the loader of `Domain.containerRegistries`. Each group of
// keys is read with one list of the relations of all its parents, one page for each parent.
func newRegistryListLoader(r *Resolver, opts ...dataloadgen.Option) *registryListLoader {
	return newListLoader(r.registryLists, opts...)
}

// registryLists reads the page of the relations of each domain of parents.
func (r *Resolver) registryLists(ctx context.Context, parents []uuid.UUID, args registryArgs) (listPages[uuid.UUID, *gen.DomainContainerRegistryPage], error) {
	in := domain.RegistryListInput{Filter: args.Filter, Page: args.Page, Skip: args.Skip}
	for _, p := range parents {
		in.Domains = append(in.Domains, domainID(p))
	}
	res, err := r.DomainRegistries.List(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.DomainContainerRegistryPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.DomainContainerRegistryPage, len(res.Successes))
	for _, list := range res.Successes {
		pages[list.DomainID.UUID()] = registryPage(list.Page)
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	return listPages[uuid.UUID, *gen.DomainContainerRegistryPage]{Pages: pages, Failed: failed}, nil
}

// registryListPage returns the page of the relations under the domain, through the loader of
// the request.
func registryListPage(ctx context.Context, l *registryListLoader, parent uuid.UUID, filter *gen.DomainContainerRegistryFilter, limit, offset *int, skip query.Skip) (*gen.DomainContainerRegistryPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	name, err := argsName(struct {
		Filter *gen.DomainContainerRegistryFilter
		Limit  *int
		Offset *int
		Skip   query.Skip
	}{filter, limit, offset, skip})
	if err != nil {
		return nil, err
	}
	args := registryArgs{Page: page, Skip: skip}
	if filter != nil {
		args.Filter = registryFilter(*filter)
	}
	return l.load(ctx, parent, name, args)
}

func registryPage(res query.Result[domain.RegistryRelation]) *gen.DomainContainerRegistryPage {
	out := &gen.DomainContainerRegistryPage{Items: make([]*gen.DomainContainerRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, rel := range res.Items {
		out.Items = append(out.Items, registryNode(rel))
	}
	return out
}

// registryFilter converts the filter of the relations under a domain.
func registryFilter(f gen.DomainContainerRegistryFilter) domain.RegistryFilter {
	return domain.RegistryFilter{DomainID: uuidFilter(f.DomainID), RegistryID: uuidFilter(f.ContainerRegistryID)}
}

// globalRegistryFilter converts the filter of the search of every relation.
func globalRegistryFilter(f gen.AdminDomainContainerRegistryFilter) domain.RegistryFilter {
	out := registryFilter(gen.DomainContainerRegistryFilter{DomainID: f.DomainID, ContainerRegistryID: f.ContainerRegistryID})
	out.And, out.Or, out.Not = nestedRegistryFilters(f.And), nestedRegistryFilters(f.Or), nestedRegistryFilters(f.Not)
	return out
}

// nestedRegistryFilters converts the list of a nested filter; a nil list is nil.
func nestedRegistryFilters(list []*gen.AdminDomainContainerRegistryFilter) []domain.RegistryFilter {
	if list == nil {
		return nil
	}
	out := make([]domain.RegistryFilter, len(list))
	for i, f := range list {
		out[i] = globalRegistryFilter(*f)
	}
	return out
}

// registryRelationFilter converts the condition of a domain search on the relations under
// the domain.
func registryRelationFilter(f *gen.DomainContainerRegistryRelationFilter) *domain.RegistryRelationFilter {
	if f == nil {
		return nil
	}
	conv := func(in *gen.DomainContainerRegistryFilter) *domain.RegistryFilter {
		if in == nil {
			return nil
		}
		out := registryFilter(*in)
		return &out
	}
	return &domain.RegistryRelationFilter{Some: conv(f.Some), Every: conv(f.Every), None: conv(f.None), Exists: f.Exists}
}

func uuidFilter(u *gen.UUIDFilter) *query.UUIDFilter {
	if u == nil {
		return nil
	}
	return &query.UUIDFilter{Equals: u.Equals, In: u.In, NotEquals: u.NotEquals, NotIn: u.NotIn}
}
