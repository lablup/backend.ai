package domainsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/domains/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops        domainapi.Ops
	registries domainapi.RegistryOps
	storage    domainapi.StorageAssignments
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores domainapi.Stores, v *validate.Validator) {
	if stores.Storage == nil {
		panic("domainsrest: the storage group assignments are not given")
	}
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Domains, registries: stores.Registries, storage: stores.Storage}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateDomain creates a domain.
func (h *Handler) AdminCreateDomain(ctx context.Context, req gen.AdminCreateDomainRequestObject) (gen.AdminCreateDomainResponseObject, error) {
	name, err := entity.ParseDomainName(req.Body.Name)
	if err != nil {
		return nil, domainapi.InvalidName(errcode.Create, err)
	}
	d, err := h.ops.Create(ctx, domain.CreateInput{Name: name, Description: req.Body.Description})
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, d, false)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateDomain201JSONResponse(out), nil
}

// GetDomain reads one domain.
func (h *Handler) GetDomain(ctx context.Context, req gen.GetDomainRequestObject) (gen.GetDomainResponseObject, error) {
	d, err := h.ops.Get(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, d, true)
	if err != nil {
		return nil, err
	}
	return gen.GetDomain200JSONResponse(out), nil
}

// AdminSearchDomains reads one page of domains.
func (h *Handler) AdminSearchDomains(ctx context.Context, req gen.AdminSearchDomainsRequestObject) (gen.AdminSearchDomainsResponseObject, error) {
	var in domain.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	items, err := h.responses(ctx, res.Items, true)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchDomains200JSONResponse(gen.DomainPage{Items: items, TotalCount: res.Total}), nil
}

// UpdateDomain changes the fields sent.
func (h *Handler) UpdateDomain(ctx context.Context, req gen.UpdateDomainRequestObject) (gen.UpdateDomainResponseObject, error) {
	in, err := updateInput(*req.Body, errcode.Update)
	if err != nil {
		return nil, err
	}
	d, err := h.ops.Update(ctx, domainID(req.DomainId), in)
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, d, false)
	if err != nil {
		return nil, err
	}
	return gen.UpdateDomain200JSONResponse(out), nil
}

// DeleteDomain soft deletes a domain.
func (h *Handler) DeleteDomain(ctx context.Context, req gen.DeleteDomainRequestObject) (gen.DeleteDomainResponseObject, error) {
	d, err := h.ops.SoftDelete(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, d, false)
	if err != nil {
		return nil, err
	}
	return gen.DeleteDomain200JSONResponse(out), nil
}

// RestoreDomain restores a soft deleted domain.
func (h *Handler) RestoreDomain(ctx context.Context, req gen.RestoreDomainRequestObject) (gen.RestoreDomainResponseObject, error) {
	d, err := h.ops.Restore(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, d, false)
	if err != nil {
		return nil, err
	}
	return gen.RestoreDomain200JSONResponse(out), nil
}

// PurgeDomain requests the permanent deletion of a soft deleted domain.
func (h *Handler) PurgeDomain(ctx context.Context, req gen.PurgeDomainRequestObject) (gen.PurgeDomainResponseObject, error) {
	d, err := h.ops.Purge(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	out, err := h.respond(ctx, d, false)
	if err != nil {
		return nil, err
	}
	return gen.PurgeDomain202JSONResponse(out), nil
}

// PartialBulkUpdateDomain updates each domain of the items.
func (h *Handler) PartialBulkUpdateDomain(ctx context.Context, req gen.PartialBulkUpdateDomainRequestObject) (gen.PartialBulkUpdateDomainResponseObject, error) {
	items := make([]domain.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input, errcode.Update)
		if err != nil {
			return nil, err
		}
		items[i] = domain.UpdateItem{ID: domainID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateDomain200JSONResponse(out), nil
}

// PartialBulkDeleteDomain soft deletes each domain of the ids.
func (h *Handler) PartialBulkDeleteDomain(ctx context.Context, req gen.PartialBulkDeleteDomainRequestObject) (gen.PartialBulkDeleteDomainResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, domainIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteDomain200JSONResponse(out), nil
}

// PartialBulkRestoreDomain restores each domain of the ids.
func (h *Handler) PartialBulkRestoreDomain(ctx context.Context, req gen.PartialBulkRestoreDomainRequestObject) (gen.PartialBulkRestoreDomainResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, domainIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreDomain200JSONResponse(out), nil
}

// PartialBulkPurgeDomain requests the permanent deletion of each domain of the ids.
func (h *Handler) PartialBulkPurgeDomain(ctx context.Context, req gen.PartialBulkPurgeDomainRequestObject) (gen.PartialBulkPurgeDomainResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, domainIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeDomain202JSONResponse(out), nil
}

// LinkDomainContainerRegistry relates one domain and one container registry.
func (h *Handler) LinkDomainContainerRegistry(ctx context.Context, req gen.LinkDomainContainerRegistryRequestObject) (gen.LinkDomainContainerRegistryResponseObject, error) {
	r, err := h.registries.Link(ctx, relation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkDomainContainerRegistry200JSONResponse{DomainId: r.DomainID.UUID(), ContainerRegistryId: r.RegistryID.UUID()}, nil
}

// UnlinkDomainContainerRegistry unrelates one domain and one container registry.
func (h *Handler) UnlinkDomainContainerRegistry(ctx context.Context, req gen.UnlinkDomainContainerRegistryRequestObject) (gen.UnlinkDomainContainerRegistryResponseObject, error) {
	r, err := h.registries.Unlink(ctx, relation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkDomainContainerRegistry200JSONResponse{DomainId: r.DomainID.UUID(), ContainerRegistryId: r.RegistryID.UUID()}, nil
}

// PartialBulkLinkDomainContainerRegistry relates each domain and container registry pair.
func (h *Handler) PartialBulkLinkDomainContainerRegistry(ctx context.Context, req gen.PartialBulkLinkDomainContainerRegistryRequestObject) (gen.PartialBulkLinkDomainContainerRegistryResponseObject, error) {
	res, err := h.registries.PartialBulkLink(ctx, relations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkDomainContainerRegistryPayload{
		Successes: make([]gen.DomainContainerRegistry, 0, len(res.Successes)),
		Failed:    relationFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, gen.DomainContainerRegistry{DomainId: r.DomainID.UUID(), ContainerRegistryId: r.RegistryID.UUID()})
	}
	return gen.PartialBulkLinkDomainContainerRegistry200JSONResponse(out), nil
}

// PartialBulkUnlinkDomainContainerRegistry unrelates each domain and container registry pair.
func (h *Handler) PartialBulkUnlinkDomainContainerRegistry(ctx context.Context, req gen.PartialBulkUnlinkDomainContainerRegistryRequestObject) (gen.PartialBulkUnlinkDomainContainerRegistryResponseObject, error) {
	res, err := h.registries.PartialBulkUnlink(ctx, relations(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkDomainContainerRegistryPayload{
		Successes: make([]gen.UnlinkedDomainContainerRegistry, 0, len(res.Successes)),
		Failed:    relationFailures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, gen.UnlinkedDomainContainerRegistry{DomainId: r.DomainID.UUID(), ContainerRegistryId: r.RegistryID.UUID()})
	}
	return gen.PartialBulkUnlinkDomainContainerRegistry200JSONResponse(out), nil
}

func relation(it gen.DomainContainerRegistryPairInput) domain.RegistryRelation {
	return domain.RegistryRelation{DomainID: domainID(it.DomainId), RegistryID: entity.NewID[entity.ContainerRegistryNamespaceKind](it.ContainerRegistryId)}
}

func relations(items []gen.DomainContainerRegistryPairInput) []domain.RegistryRelation {
	out := make([]domain.RegistryRelation, len(items))
	for i, it := range items {
		out[i] = relation(it)
	}
	return out
}

func relationFailures(failed []query.Failure[domain.RegistryRelation]) []gen.DomainContainerRegistryFailure {
	out := make([]gen.DomainContainerRegistryFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, gen.DomainContainerRegistryFailure{
			DomainId: f.ID.DomainID.UUID(), ContainerRegistryId: f.ID.RegistryID.UUID(), Message: domainapi.FailureMessage(f.Err),
		})
	}
	return out
}

func domainID(id openapi_types.UUID) entity.DomainID { return entity.NewID[entity.DomainKind](id) }

func domainIDs(ids []openapi_types.UUID) []entity.DomainID {
	out := make([]entity.DomainID, len(ids))
	for i, id := range ids {
		out[i] = domainID(id)
	}
	return out
}

// updateInput converts an update body. A name that is nil or left out is omitted; a
// description left out is omitted and one sent as null is cleared.
func updateInput(b gen.UpdateDomainInput, op errcode.Operation) (domain.UpdateInput, error) {
	var in domain.UpdateInput
	if b.Name != nil {
		name, err := entity.ParseDomainName(*b.Name)
		if err != nil {
			return domain.UpdateInput{}, domainapi.InvalidName(op, err)
		}
		in.Name = patch.Set(name)
	}
	in.Description = b.Description
	return in, nil
}

func response(d domain.Domain) gen.Domain {
	out := gen.Domain{
		Id:               d.ID.UUID(),
		Name:             string(d.Name),
		Description:      d.Description,
		IsDefault:        d.IsDefault,
		ResourcePolicyId: optID(d.ResourcePolicyID),
		State:            gen.DomainState(d.State),
		CreatedAt:        d.CreatedAt,
		UpdatedAt:        d.UpdatedAt,
	}
	if d.DesiredState != lifecycle.NoRequest {
		s := gen.DomainDesiredState(d.DesiredState)
		out.DesiredState = &s
	}
	return out
}

func (h *Handler) payload(ctx context.Context, res query.Partial[entity.DomainID, domain.Domain]) (gen.PartialBulkDomainPayload, error) {
	out := gen.PartialBulkDomainPayload{Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	var err error
	if out.Successes, err = h.responses(ctx, res.Successes, false); err != nil {
		return out, err
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out, nil
}

// respond converts one domain with its storage group assignments. strict is as in responses.
func (h *Handler) respond(ctx context.Context, d domain.Domain, strict bool) (gen.Domain, error) {
	out, err := h.responses(ctx, []domain.Domain{d}, strict)
	if err != nil {
		return gen.Domain{}, err
	}
	return out[0], nil
}

// responses converts the domains with their storage group assignments, read with one query
// for all the domains. A domain whose assignments are not readable is an error when strict (a
// read) and has an empty list otherwise (a write has done its work).
func (h *Handler) responses(ctx context.Context, domains []domain.Domain, strict bool) ([]gen.Domain, error) {
	out := make([]gen.Domain, len(domains))
	if len(domains) == 0 {
		return out, nil
	}
	ids := make([]entity.DomainID, len(domains))
	for i, d := range domains {
		ids[i] = d.ID
	}
	storage, err := h.storage.DomainAssignmentLists(ctx, ids)
	if err != nil {
		return nil, err
	}
	if strict {
		for _, f := range storage.Failed {
			return nil, f.Err
		}
	}
	storageOf := make(map[entity.DomainID][]gen.DomainStorageGroupAssignment, len(ids))
	for _, l := range storage.Successes {
		items := make([]gen.DomainStorageGroupAssignment, len(l.Items))
		for i, a := range l.Items {
			items[i] = gen.DomainStorageGroupAssignment{
				DomainId: a.DomainID.UUID(), StorageGroupId: a.StorageGroupID.UUID(),
				StoragePolicyId: optID(a.StoragePolicyID), StorageProfileId: optID(a.StorageProfileID),
				CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
			}
		}
		storageOf[l.DomainID] = items
	}
	for i, d := range domains {
		out[i] = response(d)
		out[i].StorageGroupAssignments = storageOf[d.ID]
		if out[i].StorageGroupAssignments == nil {
			out[i].StorageGroupAssignments = []gen.DomainStorageGroupAssignment{}
		}
	}
	return out, nil
}

// orders converts the order keys. The request validation guarantees one property per key;
// a direction that is not asc or desc is invalid input.
func orders(keys []gen.DomainOrderBy) ([]query.Order[domain.OrderField], error) {
	out := make([]query.Order[domain.OrderField], 0, len(keys))
	for _, k := range keys {
		var field domain.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = domain.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = domain.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = domain.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(domainapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[domain.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func globalFilter(f gen.AdminDomainFilter) (domain.Filter, error) {
	out, err := baseFilter(gen.DomainFilter{
		CreatedAt: f.CreatedAt, Description: f.Description, DesiredState: f.DesiredState, Id: f.Id,
		Name: f.Name, State: f.State, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return domain.Filter{}, err
	}
	out.ContainerRegistries = registryRelationFilter(f.ContainerRegistries)
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND); err != nil {
		return domain.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return domain.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return domain.Filter{}, err
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminDomainFilter) ([]domain.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]domain.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// baseFilter converts the fields of the entity.
func baseFilter(f gen.DomainFilter) (domain.Filter, error) {
	var out domain.Filter
	var err error
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Description = restfilter.String((*restfilter.StringInput)(f.Description))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	if out.State, err = restfilter.EnumFilter[gen.DomainState, lifecycle.State](domainapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainState])(f.State)); err != nil {
		return out, err
	}
	if out.DesiredState, err = restfilter.EnumFilter[gen.DomainDesiredState, lifecycle.DesiredState](domainapi.InvalidFilter, (*restfilter.EnumInput[gen.DomainDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}

func optID[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}
