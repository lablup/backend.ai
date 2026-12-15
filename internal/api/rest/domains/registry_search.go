package domainsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/domains/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/domain"
)

// AdminSearchDomainContainerRegistries reads one page of the relations of every domain.
func (h *Handler) AdminSearchDomainContainerRegistries(ctx context.Context, req gen.AdminSearchDomainContainerRegistriesRequestObject) (gen.AdminSearchDomainContainerRegistriesResponseObject, error) {
	var in domain.RegistrySearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = globalRegistryFilter(*b.Filter)
		}
	}
	res, err := h.registries.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.DomainContainerRegistryPage{Items: make([]gen.DomainContainerRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, gen.DomainContainerRegistry{DomainId: r.DomainID.UUID(), ContainerRegistryId: r.RegistryID.UUID()})
	}
	return gen.AdminSearchDomainContainerRegistries200JSONResponse(out), nil
}

// registryFilter converts the filter of the fields of a relation.
func registryFilter(f gen.DomainContainerRegistryFilter) domain.RegistryFilter {
	return domain.RegistryFilter{DomainID: restfilter.UUID((*restfilter.UUIDInput)(f.DomainId)), RegistryID: restfilter.UUID((*restfilter.UUIDInput)(f.ContainerRegistryId))}
}

func globalRegistryFilter(f gen.AdminDomainContainerRegistryFilter) domain.RegistryFilter {
	out := registryFilter(gen.DomainContainerRegistryFilter{DomainId: f.DomainId, ContainerRegistryId: f.ContainerRegistryId})
	out.And, out.Or, out.Not = nestedRegistryFilters(f.AND), nestedRegistryFilters(f.OR), nestedRegistryFilters(f.NOT)
	return out
}

// nestedRegistryFilters converts the list of a nested filter; a nil list is nil.
func nestedRegistryFilters(list *[]gen.AdminDomainContainerRegistryFilter) []domain.RegistryFilter {
	if list == nil {
		return nil
	}
	out := make([]domain.RegistryFilter, len(*list))
	for i, f := range *list {
		out[i] = globalRegistryFilter(f)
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
