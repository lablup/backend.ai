package domainsrest

import (
	"context"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/domains/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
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
	ops domainapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops domainapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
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
	return gen.AdminCreateDomain201JSONResponse(response(d)), nil
}

// GetDomain reads one domain.
func (h *Handler) GetDomain(ctx context.Context, req gen.GetDomainRequestObject) (gen.GetDomainResponseObject, error) {
	d, err := h.ops.Get(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	return gen.GetDomain200JSONResponse(response(d)), nil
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
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.AdminSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.DomainPage{Items: make([]gen.Domain, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		out.Items = append(out.Items, response(d))
	}
	return gen.AdminSearchDomains200JSONResponse(out), nil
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
	return gen.UpdateDomain200JSONResponse(response(d)), nil
}

// DeleteDomain soft deletes a domain.
func (h *Handler) DeleteDomain(ctx context.Context, req gen.DeleteDomainRequestObject) (gen.DeleteDomainResponseObject, error) {
	d, err := h.ops.SoftDelete(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteDomain200JSONResponse(response(d)), nil
}

// RestoreDomain restores a soft deleted domain.
func (h *Handler) RestoreDomain(ctx context.Context, req gen.RestoreDomainRequestObject) (gen.RestoreDomainResponseObject, error) {
	d, err := h.ops.Restore(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreDomain200JSONResponse(response(d)), nil
}

// PurgeDomain requests the permanent deletion of a soft deleted domain.
func (h *Handler) PurgeDomain(ctx context.Context, req gen.PurgeDomainRequestObject) (gen.PurgeDomainResponseObject, error) {
	d, err := h.ops.Purge(ctx, domainID(req.DomainId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeDomain202JSONResponse(response(d)), nil
}

// PartialBulkUpdateDomain updates each domain of the items.
func (h *Handler) PartialBulkUpdateDomain(ctx context.Context, req gen.PartialBulkUpdateDomainRequestObject) (gen.PartialBulkUpdateDomainResponseObject, error) {
	items := make([]domain.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		if err := requiredItem(i, it); err != nil {
			return nil, err
		}
		in, err := updateInput(*it.Input, errcode.Update)
		if err != nil {
			return nil, err
		}
		items[i] = domain.UpdateItem{ID: domainID(*it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateDomain200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteDomain soft deletes each domain of the ids.
func (h *Handler) PartialBulkDeleteDomain(ctx context.Context, req gen.PartialBulkDeleteDomainRequestObject) (gen.PartialBulkDeleteDomainResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, domainIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteDomain200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreDomain restores each domain of the ids.
func (h *Handler) PartialBulkRestoreDomain(ctx context.Context, req gen.PartialBulkRestoreDomainRequestObject) (gen.PartialBulkRestoreDomainResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, domainIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreDomain200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeDomain requests the permanent deletion of each domain of the ids.
func (h *Handler) PartialBulkPurgeDomain(ctx context.Context, req gen.PartialBulkPurgeDomainRequestObject) (gen.PartialBulkPurgeDomainResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, domainIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeDomain202JSONResponse(payload(res)), nil
}

// requiredItem rejects an item that lacks id or input: the generated type holds both as
// pointers, so a missing property is nil.
func requiredItem(i int, it gen.PartialBulkUpdateDomainItemInput) error {
	switch {
	case it.Id == nil:
		return domainapi.InvalidInput(errcode.Update, fmt.Sprintf("items[%d].id is required", i))
	case it.Input == nil:
		return domainapi.InvalidInput(errcode.Update, fmt.Sprintf("items[%d].input is required", i))
	}
	return nil
}

// LinkDomainContainerRegistry relates one domain and one container registry.
func (h *Handler) LinkDomainContainerRegistry(ctx context.Context, req gen.LinkDomainContainerRegistryRequestObject) (gen.LinkDomainContainerRegistryResponseObject, error) {
	r, err := h.ops.LinkRegistry(ctx, relation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkDomainContainerRegistry200JSONResponse{DomainId: r.DomainID.UUID(), ContainerRegistryId: r.RegistryID.UUID()}, nil
}

// UnlinkDomainContainerRegistry unrelates one domain and one container registry.
func (h *Handler) UnlinkDomainContainerRegistry(ctx context.Context, req gen.UnlinkDomainContainerRegistryRequestObject) (gen.UnlinkDomainContainerRegistryResponseObject, error) {
	r, err := h.ops.UnlinkRegistry(ctx, relation(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkDomainContainerRegistry200JSONResponse{DomainId: r.DomainID.UUID(), ContainerRegistryId: r.RegistryID.UUID()}, nil
}

// PartialBulkLinkDomainContainerRegistry relates each domain and container registry pair.
func (h *Handler) PartialBulkLinkDomainContainerRegistry(ctx context.Context, req gen.PartialBulkLinkDomainContainerRegistryRequestObject) (gen.PartialBulkLinkDomainContainerRegistryResponseObject, error) {
	res, err := h.ops.PartialBulkLinkRegistries(ctx, relations(req.Body.Items))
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
	res, err := h.ops.PartialBulkUnlinkRegistries(ctx, relations(req.Body.Items))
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
	return domain.RegistryRelation{DomainID: domainID(it.DomainId), RegistryID: entity.NewID[entity.ContainerRegistryKind](it.ContainerRegistryId)}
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
		Id:          d.ID.UUID(),
		Name:        string(d.Name),
		Description: d.Description,
		IsDefault:   d.IsDefault,
		State:       gen.DomainState(d.State),
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
	}
	if d.DesiredState != lifecycle.NoRequest {
		s := gen.DomainDesiredState(d.DesiredState)
		out.DesiredState = &s
	}
	return out
}

func payload(res query.Partial[entity.DomainID, domain.Domain]) gen.PartialBulkDomainPayload {
	out := gen.PartialBulkDomainPayload{
		Successes: make([]gen.Domain, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, d := range res.Successes {
		out.Successes = append(out.Successes, response(d))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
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
		if !dir.Valid() {
			return nil, domainapi.InvalidFilter(fmt.Sprintf("%q is not an order direction", string(dir)))
		}
		d := query.Asc
		if dir == gen.Desc {
			d = query.Desc
		}
		out = append(out, query.Order[domain.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func adminFilter(f gen.AdminDomainFilter) (domain.Filter, error) {
	out, err := baseFilter(gen.DomainFilter{
		CreatedAt: f.CreatedAt, Description: f.Description, DesiredState: f.DesiredState, Id: f.Id,
		Name: f.Name, State: f.State, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return domain.Filter{}, err
	}
	out.ContainerRegistries = registryRelationFilter(f.ContainerRegistries)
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
		c, err := adminFilter(f)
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
	if out.Name, err = stringFilter(f.Name); err != nil {
		return out, err
	}
	if out.Description, err = stringFilter(f.Description); err != nil {
		return out, err
	}
	out.EntityID = uuidFilter(f.Id)
	if s := f.State; s != nil {
		if out.State, err = enumFilter[gen.DomainState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	if s := f.DesiredState; s != nil {
		if out.DesiredState, err = enumFilter[gen.DomainDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn); err != nil {
			return out, err
		}
	}
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	return out, nil
}

// validEnum is a generated enum type: the request validation does not check its values.
type validEnum interface {
	~string
	Valid() bool
}

// enumFilter converts the operators of a generated enum filter to the filter of the
// domain type D. A value that is not a member of the enum is invalid input.
func enumFilter[G validEnum, D ~string](equals, notEquals *G, in, notIn *[]G) (*query.EnumFilter[D], error) {
	out := &query.EnumFilter[D]{}
	one := func(v *G) (*D, error) {
		if v == nil {
			return nil, nil
		}
		if !(*v).Valid() {
			return nil, domainapi.InvalidFilter(fmt.Sprintf("%q is not a value of the enum", string(*v)))
		}
		c := D(*v)
		return &c, nil
	}
	many := func(vs *[]G) ([]D, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]D, len(*vs))
		for i, v := range *vs {
			c, err := one(&v)
			if err != nil {
				return nil, err
			}
			out[i] = *c
		}
		return out, nil
	}
	var err error
	if out.Equals, err = one(equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(notEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(in); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(notIn); err != nil {
		return nil, err
	}
	return out, nil
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// stringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, domainapi.InvalidFilter(domainapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}
