package storagepoliciesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/storagepolicies/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storagepolicyapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops storagepolicyapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops storagepolicyapi.Ops, v *validate.Validator) {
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

// AdminCreateStoragePolicy creates a storage policy.
func (h *Handler) AdminCreateStoragePolicy(ctx context.Context, req gen.AdminCreateStoragePolicyRequestObject) (gen.AdminCreateStoragePolicyResponseObject, error) {
	b := req.Body
	perms, err := storagepolicyapi.ParsePermissions(errcode.Create, permissionStrings(b.Permissions))
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, storagepolicy.CreateInput{
		Name: b.Name, MaxVfolderCount: b.MaxVfolderCount, MaxQuotaScopeSize: b.MaxQuotaScopeSize, Permissions: perms,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateStoragePolicy201JSONResponse(response(v)), nil
}

// GetStoragePolicy reads one storage policy.
func (h *Handler) GetStoragePolicy(ctx context.Context, req gen.GetStoragePolicyRequestObject) (gen.GetStoragePolicyResponseObject, error) {
	v, err := h.ops.Get(ctx, policyID(req.StoragePolicyId))
	if err != nil {
		return nil, err
	}
	return gen.GetStoragePolicy200JSONResponse(response(v)), nil
}

// AdminSearchStoragePolicies reads one page of storage policies.
func (h *Handler) AdminSearchStoragePolicies(ctx context.Context, req gen.AdminSearchStoragePoliciesRequestObject) (gen.AdminSearchStoragePoliciesResponseObject, error) {
	var in storagepolicy.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchStoragePolicies200JSONResponse(pageOf(res)), nil
}

// ScopedSearchStoragePolicies reads one page of the storage policies the named users, projects
// and domains use.
func (h *Handler) ScopedSearchStoragePolicies(ctx context.Context, req gen.ScopedSearchStoragePoliciesRequestObject) (gen.ScopedSearchStoragePoliciesResponseObject, error) {
	b := req.Body
	scopes, err := storagepolicyapi.Scopes(deref(b.Scope.UserIds), deref(b.Scope.ProjectIds), deref(b.Scope.DomainIds))
	if err != nil {
		return nil, err
	}
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchStoragePolicies200JSONResponse(pageOf(res)), nil
}

// AdminAggregateStoragePolicies counts the storage policies that match the filter.
func (h *Handler) AdminAggregateStoragePolicies(ctx context.Context, req gen.AdminAggregateStoragePoliciesRequestObject) (gen.AdminAggregateStoragePoliciesResponseObject, error) {
	var in storagepolicy.AggregateInput
	if b := req.Body; b != nil && b.Filter != nil {
		var err error
		if in.Filter, err = adminFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateStoragePolicies200JSONResponse{Total: gen.StoragePolicyAggregateValues{Count: int(res.Total.Count)}}, nil
}

// UpdateStoragePolicy changes the fields sent.
func (h *Handler) UpdateStoragePolicy(ctx context.Context, req gen.UpdateStoragePolicyRequestObject) (gen.UpdateStoragePolicyResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, policyID(req.StoragePolicyId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateStoragePolicy200JSONResponse(response(v)), nil
}

// PurgeStoragePolicy deletes a storage policy.
func (h *Handler) PurgeStoragePolicy(ctx context.Context, req gen.PurgeStoragePolicyRequestObject) (gen.PurgeStoragePolicyResponseObject, error) {
	v, err := h.ops.Purge(ctx, policyID(req.StoragePolicyId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeStoragePolicy200JSONResponse(response(v)), nil
}

// PartialBulkUpdateStoragePolicy updates each storage policy of the items.
func (h *Handler) PartialBulkUpdateStoragePolicy(ctx context.Context, req gen.PartialBulkUpdateStoragePolicyRequestObject) (gen.PartialBulkUpdateStoragePolicyResponseObject, error) {
	items := make([]storagepolicy.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = storagepolicy.UpdateItem{ID: policyID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateStoragePolicy200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeStoragePolicy deletes each storage policy of the ids.
func (h *Handler) PartialBulkPurgeStoragePolicy(ctx context.Context, req gen.PartialBulkPurgeStoragePolicyRequestObject) (gen.PartialBulkPurgeStoragePolicyResponseObject, error) {
	ids := make([]entity.StoragePolicyID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = policyID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeStoragePolicy200JSONResponse(payload(res)), nil
}

func policyID(id openapi_types.UUID) entity.StoragePolicyID {
	return entity.NewID[entity.StoragePolicyKind](id)
}

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}

func permissionStrings(p *[]gen.StorageVolumePermission) []string {
	if p == nil {
		return nil
	}
	out := make([]string, len(*p))
	for i, v := range *p {
		out[i] = string(v)
	}
	return out
}

func updateInput(b gen.UpdateStoragePolicyInput) (storagepolicy.UpdateInput, error) {
	perms, err := storagepolicyapi.ParsePermissions(errcode.Update, permissionStrings(b.Permissions))
	if err != nil {
		return storagepolicy.UpdateInput{}, err
	}
	in := storagepolicy.UpdateInput{MaxVfolderCount: b.MaxVfolderCount, MaxQuotaScopeSize: b.MaxQuotaScopeSize, Permissions: perms}
	if b.IsUserDefault != nil {
		in.IsUserDefault = patch.Set(*b.IsUserDefault)
	}
	if b.IsProjectDefault != nil {
		in.IsProjectDefault = patch.Set(*b.IsProjectDefault)
	}
	return in, nil
}

func response(v storagepolicy.StoragePolicy) gen.StoragePolicy {
	perms := make([]gen.StorageVolumePermission, len(v.Permissions))
	for i, p := range v.Permissions {
		perms[i] = gen.StorageVolumePermission(storagepolicyapi.PermissionName(p))
	}
	return gen.StoragePolicy{
		Id: v.ID.UUID(), Name: v.Name, MaxVfolderCount: v.MaxVfolderCount, MaxQuotaScopeSize: v.MaxQuotaScopeSize,
		Permissions: perms, IsUserDefault: v.IsUserDefault, IsProjectDefault: v.IsProjectDefault, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func pageOf(res query.Result[storagepolicy.StoragePolicy]) gen.StoragePolicyPage {
	out := gen.StoragePolicyPage{Items: make([]gen.StoragePolicy, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.StoragePolicyID, storagepolicy.StoragePolicy]) gen.PartialBulkStoragePolicyPayload {
	out := gen.PartialBulkStoragePolicyPayload{
		Successes: make([]gen.StoragePolicy, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: storagepolicyapi.FailureMessage(f.Err)})
	}
	return out
}

// searchInput converts the page and the order of a search body. The filter is the caller's.
func searchInput(limit, offset *int, order *[]gen.StoragePolicyOrderBy) (storagepolicy.SearchInput, error) {
	var in storagepolicy.SearchInput
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = page
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func orders(keys []gen.StoragePolicyOrderBy) ([]query.Order[storagepolicy.OrderField], error) {
	out := make([]query.Order[storagepolicy.OrderField], 0, len(keys))
	for _, k := range keys {
		var field storagepolicy.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = storagepolicy.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = storagepolicy.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(storagepolicyapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[storagepolicy.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}
