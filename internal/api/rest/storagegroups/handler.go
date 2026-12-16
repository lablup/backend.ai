package storagegroupsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/storagegroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storagegroupapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops storagegroupapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops storagegroupapi.Ops, v *validate.Validator) {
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

// AdminCreateStorageGroup creates a storage groupy.
func (h *Handler) AdminCreateStorageGroup(ctx context.Context, req gen.AdminCreateStorageGroupRequestObject) (gen.AdminCreateStorageGroupResponseObject, error) {
	v, err := h.ops.Create(ctx, storagegroup.CreateInput{Name: req.Body.Name})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateStorageGroup201JSONResponse(response(v)), nil
}

// GetStorageGroup reads one storage groupy.
func (h *Handler) GetStorageGroup(ctx context.Context, req gen.GetStorageGroupRequestObject) (gen.GetStorageGroupResponseObject, error) {
	v, err := h.ops.Get(ctx, groupID(req.StorageGroupId))
	if err != nil {
		return nil, err
	}
	return gen.GetStorageGroup200JSONResponse(response(v)), nil
}

// AdminSearchStorageGroups reads one page of storage groupies.
func (h *Handler) AdminSearchStorageGroups(ctx context.Context, req gen.AdminSearchStorageGroupsRequestObject) (gen.AdminSearchStorageGroupsResponseObject, error) {
	var in storagegroup.SearchInput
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
	return gen.AdminSearchStorageGroups200JSONResponse(pageOf(res)), nil
}

// AdminAggregateStorageGroups counts the storage groupies that match the filter.
func (h *Handler) AdminAggregateStorageGroups(ctx context.Context, req gen.AdminAggregateStorageGroupsRequestObject) (gen.AdminAggregateStorageGroupsResponseObject, error) {
	var in storagegroup.AggregateInput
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
	return gen.AdminAggregateStorageGroups200JSONResponse{Total: gen.StorageGroupAggregateValues{Count: int(res.Total.Count)}}, nil
}

// UpdateStorageGroup changes the fields sent.
func (h *Handler) UpdateStorageGroup(ctx context.Context, req gen.UpdateStorageGroupRequestObject) (gen.UpdateStorageGroupResponseObject, error) {
	v, err := h.ops.Update(ctx, groupID(req.StorageGroupId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateStorageGroup200JSONResponse(response(v)), nil
}

// PurgeStorageGroup deletes a storage groupy.
func (h *Handler) PurgeStorageGroup(ctx context.Context, req gen.PurgeStorageGroupRequestObject) (gen.PurgeStorageGroupResponseObject, error) {
	v, err := h.ops.Purge(ctx, groupID(req.StorageGroupId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeStorageGroup200JSONResponse(response(v)), nil
}

// PartialBulkUpdateStorageGroup updates each storage groupy of the items.
func (h *Handler) PartialBulkUpdateStorageGroup(ctx context.Context, req gen.PartialBulkUpdateStorageGroupRequestObject) (gen.PartialBulkUpdateStorageGroupResponseObject, error) {
	items := make([]storagegroup.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = storagegroup.UpdateItem{ID: groupID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateStorageGroup200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeStorageGroup deletes each storage groupy of the ids.
func (h *Handler) PartialBulkPurgeStorageGroup(ctx context.Context, req gen.PartialBulkPurgeStorageGroupRequestObject) (gen.PartialBulkPurgeStorageGroupResponseObject, error) {
	ids := make([]entity.StorageGroupID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = groupID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeStorageGroup200JSONResponse(payload(res)), nil
}

func groupID(id openapi_types.UUID) entity.StorageGroupID {
	return entity.NewID[entity.StorageGroupKind](id)
}

func updateInput(b gen.UpdateStorageGroupInput) storagegroup.UpdateInput {
	var in storagegroup.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	return in
}

func response(v storagegroup.StorageGroup) gen.StorageGroup {
	return gen.StorageGroup{Id: v.ID.UUID(), Name: v.Name, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

func pageOf(res query.Result[storagegroup.StorageGroup]) gen.StorageGroupPage {
	out := gen.StorageGroupPage{Items: make([]gen.StorageGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.StorageGroupID, storagegroup.StorageGroup]) gen.PartialBulkStorageGroupPayload {
	out := gen.PartialBulkStorageGroupPayload{
		Successes: make([]gen.StorageGroup, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: storagegroupapi.FailureMessage(f.Err)})
	}
	return out
}

// searchInput converts the page and the order of a search body. The filter is the caller's.
func searchInput(limit, offset *int, order *[]gen.StorageGroupOrderBy) (storagegroup.SearchInput, error) {
	var in storagegroup.SearchInput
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

func orders(keys []gen.StorageGroupOrderBy) ([]query.Order[storagegroup.OrderField], error) {
	out := make([]query.Order[storagegroup.OrderField], 0, len(keys))
	for _, k := range keys {
		var field storagegroup.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = storagegroup.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = storagegroup.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(storagegroupapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[storagegroup.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// ReplaceUserStorageGroupAssignments replaces all the assignments of a user.
func (h *Handler) ReplaceUserStorageGroupAssignments(ctx context.Context, req gen.ReplaceUserStorageGroupAssignmentsRequestObject) (gen.ReplaceUserStorageGroupAssignmentsResponseObject, error) {
	list, err := h.ops.ReplaceUserAssignments(ctx, entity.NewID[entity.UserKind](req.UserId), assignmentInputs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := make(gen.ReplaceUserStorageGroupAssignments200JSONResponse, len(list))
	for i, a := range list {
		out[i] = gen.UserStorageGroupAssignment{
			UserId: a.UserID.UUID(), StorageGroupId: a.StorageGroupID.UUID(),
			StoragePolicyId: policyID(a.StoragePolicyID), StorageProfileId: profileID(a.StorageProfileID),
			CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
	}
	return out, nil
}

// ReplaceProjectStorageGroupAssignments replaces all the assignments of a project.
func (h *Handler) ReplaceProjectStorageGroupAssignments(ctx context.Context, req gen.ReplaceProjectStorageGroupAssignmentsRequestObject) (gen.ReplaceProjectStorageGroupAssignmentsResponseObject, error) {
	list, err := h.ops.ReplaceProjectAssignments(ctx, entity.NewID[entity.ProjectKind](req.ProjectId), assignmentInputs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := make(gen.ReplaceProjectStorageGroupAssignments200JSONResponse, len(list))
	for i, a := range list {
		out[i] = gen.ProjectStorageGroupAssignment{
			ProjectId: a.ProjectID.UUID(), StorageGroupId: a.StorageGroupID.UUID(),
			StoragePolicyId: policyID(a.StoragePolicyID), StorageProfileId: profileID(a.StorageProfileID),
			CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
	}
	return out, nil
}

// ReplaceDomainStorageGroupAssignments replaces all the assignments of a domain.
func (h *Handler) ReplaceDomainStorageGroupAssignments(ctx context.Context, req gen.ReplaceDomainStorageGroupAssignmentsRequestObject) (gen.ReplaceDomainStorageGroupAssignmentsResponseObject, error) {
	list, err := h.ops.ReplaceDomainAssignments(ctx, entity.NewID[entity.DomainKind](req.DomainId), assignmentInputs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := make(gen.ReplaceDomainStorageGroupAssignments200JSONResponse, len(list))
	for i, a := range list {
		out[i] = gen.DomainStorageGroupAssignment{
			DomainId: a.DomainID.UUID(), StorageGroupId: a.StorageGroupID.UUID(),
			StoragePolicyId: policyID(a.StoragePolicyID), StorageProfileId: profileID(a.StorageProfileID),
			CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
	}
	return out, nil
}

func assignmentInputs(items []gen.StorageGroupAssignmentInput) []storagegroup.AssignmentInput {
	out := make([]storagegroup.AssignmentInput, len(items))
	for i, it := range items {
		out[i] = storagegroup.AssignmentInput{StorageGroupID: groupID(it.StorageGroupId)}
		if it.StoragePolicyId != nil {
			id := entity.NewID[entity.StoragePolicyKind](*it.StoragePolicyId)
			out[i].StoragePolicyID = &id
		}
		if it.StorageProfileId != nil {
			id := entity.NewID[entity.StorageProfileKind](*it.StorageProfileId)
			out[i].StorageProfileID = &id
		}
	}
	return out
}

func policyID(id *entity.StoragePolicyID) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func profileID(id *entity.StorageProfileID) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}
