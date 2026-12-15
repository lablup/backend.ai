package resourcegroupsrest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/resourcegroups/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops resourcegroupapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores resourcegroupapi.Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.ResourceGroups}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateResourceGroup creates a resource group.
func (h *Handler) AdminCreateResourceGroup(ctx context.Context, req gen.AdminCreateResourceGroupRequestObject) (gen.AdminCreateResourceGroupResponseObject, error) {
	in := createInput(*req.Body)
	rg, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	res, err := h.responses(ctx, []resourcegroup.ResourceGroup{rg}, true)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateResourceGroup201JSONResponse(res[0]), nil
}

// GetResourceGroup reads one resource group.
func (h *Handler) GetResourceGroup(ctx context.Context, req gen.GetResourceGroupRequestObject) (gen.GetResourceGroupResponseObject, error) {
	rg, err := h.ops.Get(ctx, groupID(req.ResourceGroupId))
	if err != nil {
		return nil, err
	}
	res, err := h.responses(ctx, []resourcegroup.ResourceGroup{rg}, false)
	if err != nil {
		return nil, err
	}
	return gen.GetResourceGroup200JSONResponse(res[0]), nil
}

// AdminSearchResourceGroups reads one page of resource groups.
func (h *Handler) AdminSearchResourceGroups(ctx context.Context, req gen.AdminSearchResourceGroupsRequestObject) (gen.AdminSearchResourceGroupsResponseObject, error) {
	var in resourcegroup.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	found, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	items, err := h.responses(ctx, found.Items, false)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchResourceGroups200JSONResponse(gen.ResourceGroupPage{Items: items, TotalCount: found.Total}), nil
}

// AdminAggregateResourceGroups counts the resource groups in total and by group.
func (h *Handler) AdminAggregateResourceGroups(ctx context.Context, req gen.AdminAggregateResourceGroupsRequestObject) (gen.AdminAggregateResourceGroupsResponseObject, error) {
	var in resourcegroup.AggregateInput
	var err error
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.GroupBy, err = groups(b.GroupBy); err != nil {
			return nil, err
		}
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ResourceGroupAggregate{
		Total:  gen.ResourceGroupAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ResourceGroupAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ResourceGroupAggregateGroup{Count: g.Values.Count, Key: groupKey(in.GroupBy, g.Keys)})
	}
	return gen.AdminAggregateResourceGroups200JSONResponse(out), nil
}

// UpdateResourceGroup changes the fields sent.
func (h *Handler) UpdateResourceGroup(ctx context.Context, req gen.UpdateResourceGroupRequestObject) (gen.UpdateResourceGroupResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	rg, err := h.ops.Update(ctx, groupID(req.ResourceGroupId), in)
	if err != nil {
		return nil, err
	}
	res, err := h.responses(ctx, []resourcegroup.ResourceGroup{rg}, true)
	if err != nil {
		return nil, err
	}
	return gen.UpdateResourceGroup200JSONResponse(res[0]), nil
}

// PurgeResourceGroup deletes a resource group.
func (h *Handler) PurgeResourceGroup(ctx context.Context, req gen.PurgeResourceGroupRequestObject) (gen.PurgeResourceGroupResponseObject, error) {
	rg, err := h.ops.Purge(ctx, groupID(req.ResourceGroupId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeResourceGroup200JSONResponse(response(rg, resourcegroup.Info{})), nil
}

// PartialBulkUpdateResourceGroup updates each resource group of the items.
func (h *Handler) PartialBulkUpdateResourceGroup(ctx context.Context, req gen.PartialBulkUpdateResourceGroupRequestObject) (gen.PartialBulkUpdateResourceGroupResponseObject, error) {
	items := make([]resourcegroup.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = resourcegroup.UpdateItem{ID: groupID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	out, err := h.payload(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateResourceGroup200JSONResponse(out), nil
}

// PartialBulkPurgeResourceGroup deletes each resource group of the ids.
func (h *Handler) PartialBulkPurgeResourceGroup(ctx context.Context, req gen.PartialBulkPurgeResourceGroupRequestObject) (gen.PartialBulkPurgeResourceGroupResponseObject, error) {
	ids := make([]entity.ResourceGroupID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = groupID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeResourceGroup200JSONResponse(payloadOf(res, h.noInfo)), nil
}

func groupID(id openapi_types.UUID) entity.ResourceGroupID {
	return entity.NewID[entity.ResourceGroupKind](id)
}

func createInput(b gen.CreateResourceGroupInput) resourcegroup.CreateInput {
	in := resourcegroup.CreateInput{
		Name: b.Name, Description: b.Description, IsActive: b.IsActive, IsPublic: b.IsPublic,
		IsDefault: b.IsDefault, UseHostNetwork: b.UseHostNetwork,
	}
	if b.SchedulingProfileId != nil {
		id := entity.NewID[entity.SchedulingProfileKind](*b.SchedulingProfileId)
		in.SchedulingProfileID = &id
	}
	if b.SessionProfileId != nil {
		id := entity.NewID[entity.SessionProfileKind](*b.SessionProfileId)
		in.SessionProfileID = &id
	}
	if b.AllowedSessionTypes != nil {
		in.AllowedSessionTypes = sessionTypes(*b.AllowedSessionTypes)
	}
	return in
}

// updateInput converts an update body. A field left out is omitted; a description and a
// session profile sent as null are cleared.
func updateInput(b gen.UpdateResourceGroupInput) (resourcegroup.UpdateInput, error) {
	in := resourcegroup.UpdateInput{
		Description: b.Description, IsActive: b.IsActive, IsPublic: b.IsPublic,
		IsDefault: b.IsDefault, UseHostNetwork: b.UseHostNetwork,
	}
	if b.SchedulingProfileId != nil {
		id := entity.NewID[entity.SchedulingProfileKind](*b.SchedulingProfileId)
		in.SchedulingProfileID = &id
	}
	if b.SessionProfileId.IsNull() {
		in.SessionProfileID = patch.Null[entity.SessionProfileID]()
	}
	if s, ok := b.SessionProfileId.Get(); ok {
		id, err := uuid.Parse(s)
		if err != nil {
			return resourcegroup.UpdateInput{}, resourcegroupapi.InvalidInput(errcode.Update, "session_profile_id is not a UUID")
		}
		in.SessionProfileID = patch.Set(entity.NewID[entity.SessionProfileKind](id))
	}
	if b.AllowedSessionTypes != nil {
		in.AllowedSessionTypes = sessionTypes(*b.AllowedSessionTypes)
	}
	return in, nil
}

func sessionTypes(in []gen.SessionType) []resourcegroup.SessionType {
	out := make([]resourcegroup.SessionType, len(in))
	for i, t := range in {
		out[i] = resourcegroup.SessionType(t)
	}
	return out
}

// responses converts the resource groups and reads their resources in one call. After a write
// the write is committed, so a resource group whose resources the acting user cannot read
// (the read needs READ, the write another operation) is answered with empty resources.
func (h *Handler) responses(ctx context.Context, rgs []resourcegroup.ResourceGroup, afterWrite bool) ([]gen.ResourceGroup, error) {
	out := make([]gen.ResourceGroup, 0, len(rgs))
	if len(rgs) == 0 {
		return out, nil
	}
	ids := make([]entity.ResourceGroupID, len(rgs))
	for i, rg := range rgs {
		ids[i] = rg.ID
	}
	infos, err := h.ops.Info(ctx, ids)
	if err == nil {
		err = resourcegroupapi.FirstFailure(infos)
	}
	if err != nil {
		if afterWrite {
			return h.noInfo(rgs), nil
		}
		return nil, err
	}
	byID := resourcegroupapi.InfoByID(infos)
	for _, rg := range rgs {
		out = append(out, response(rg, byID[rg.ID]))
	}
	return out, nil
}

func (h *Handler) payload(ctx context.Context, res query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup]) (gen.PartialBulkResourceGroupPayload, error) {
	items, err := h.responses(ctx, res.Successes, true)
	if err != nil {
		return gen.PartialBulkResourceGroupPayload{}, err
	}
	return partialPayload(items, res.Failed), nil
}

// noInfo converts resource groups that no longer exist: there is nothing to read their
// resources from, and the acting user may not read them.
func (*Handler) noInfo(rgs []resourcegroup.ResourceGroup) []gen.ResourceGroup {
	out := make([]gen.ResourceGroup, len(rgs))
	for i, rg := range rgs {
		out[i] = response(rg, resourcegroup.Info{})
	}
	return out
}

func payloadOf(res query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], convert func([]resourcegroup.ResourceGroup) []gen.ResourceGroup) gen.PartialBulkResourceGroupPayload {
	return partialPayload(convert(res.Successes), res.Failed)
}

func partialPayload(items []gen.ResourceGroup, failed []query.Failure[entity.ResourceGroupID]) gen.PartialBulkResourceGroupPayload {
	out := gen.PartialBulkResourceGroupPayload{Successes: items, Failed: make([]gen.PartialBulkFailure, 0, len(failed))}
	for _, f := range failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: resourcegroupapi.FailureMessage(f.Err)})
	}
	return out
}

func response(rg resourcegroup.ResourceGroup, info resourcegroup.Info) gen.ResourceGroup {
	out := gen.ResourceGroup{
		Id: rg.ID.UUID(), Name: rg.Name, Description: rg.Description,
		IsActive: rg.IsActive, IsPublic: rg.IsPublic, IsDefault: rg.IsDefault, UseHostNetwork: rg.UseHostNetwork,
		SchedulingProfileId: rg.SchedulingProfileID.UUID(),
		AllowedSessionTypes: make([]gen.SessionType, len(rg.AllowedSessionTypes)),
		ResourceInfo: gen.ResourceInfo{
			Capacity: slots(info.Capacity), Used: slots(info.Used), Free: slots(info.Free), MaxPerNode: slots(info.MaxPerNode),
		},
		CreatedAt: rg.CreatedAt, UpdatedAt: rg.UpdatedAt,
	}
	if rg.SessionProfileID != nil {
		id := rg.SessionProfileID.UUID()
		out.SessionProfileId = &id
	}
	for i, t := range rg.AllowedSessionTypes {
		out.AllowedSessionTypes[i] = gen.SessionType(t)
	}
	return out
}

func slots(in []resourcegroup.Slot) []gen.ResourceSlotQuantity {
	out := make([]gen.ResourceSlotQuantity, len(in))
	for i, s := range in {
		out[i] = gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: s.Quantity}
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.ResourceGroupOrderBy) ([]query.Order[resourcegroup.OrderField], error) {
	out := make([]query.Order[resourcegroup.OrderField], 0, len(keys))
	for _, k := range keys {
		var field resourcegroup.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = resourcegroup.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = resourcegroup.OrderName, *k.Name
		default:
			continue
		}
		d, err := direction(dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[resourcegroup.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

// direction converts an order direction; a value that is not asc or desc is invalid input.
func direction(dir gen.OrderDirection) (query.Direction, error) {
	switch dir {
	case gen.Asc:
		return query.Asc, nil
	case gen.Desc:
		return query.Desc, nil
	}
	return query.Asc, resourcegroupapi.InvalidFilter(fmt.Sprintf("%q is not an order direction", string(dir)))
}

// groups converts the group fields a request sets. Only schedulingProfileId is supported.
func groups(g *gen.ResourceGroupGroupBy) ([]query.Group[resourcegroup.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	if g.IsActive != nil || g.IsPublic != nil {
		return nil, resourcegroupapi.InvalidFilter(resourcegroupapi.UnsupportedGroup)
	}
	var out []query.Group[resourcegroup.GroupField]
	if g.SchedulingProfileId != nil {
		out = append(out, query.Group[resourcegroup.GroupField]{Field: resourcegroup.GroupSchedulingProfile})
	}
	return out, nil
}

func aggregateOrders(keys []gen.ResourceGroupAggregateOrderBy) ([]query.Order[resourcegroup.AggregatePart], error) {
	out := make([]query.Order[resourcegroup.AggregatePart], 0, len(keys))
	for _, k := range keys {
		if k.IsActive != nil || k.IsPublic != nil {
			return nil, resourcegroupapi.InvalidFilter(resourcegroupapi.UnsupportedGroup)
		}
		var part resourcegroup.AggregatePart
		var dir gen.OrderDirection
		switch {
		case k.SchedulingProfileId != nil:
			part, dir = resourcegroup.PartSchedulingProfile, *k.SchedulingProfileId
		case k.Count != nil:
			part, dir = resourcegroup.PartCount, *k.Count
		default:
			continue
		}
		d, err := direction(dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[resourcegroup.AggregatePart]{Field: part, Direction: d})
	}
	return out, nil
}

// groupKey puts the keys of a group on the fields of the request; a field not in the request
// is left out.
func groupKey(groups []query.Group[resourcegroup.GroupField], keys []query.GroupKey) gen.ResourceGroupGroupKey {
	var out gen.ResourceGroupGroupKey
	for i, g := range groups {
		if g.Field == resourcegroup.GroupSchedulingProfile && keys[i].UUID != nil {
			out.SchedulingProfileId = patch.Set(keys[i].UUID.String())
		}
	}
	return out
}

func filter(f gen.AdminResourceGroupFilter) (resourcegroup.Filter, error) {
	if f.Domains != nil || f.Projects != nil || f.Users != nil || f.Sessions != nil || f.Deployments != nil {
		return resourcegroup.Filter{}, resourcegroupapi.InvalidFilter(resourcegroupapi.UnsupportedRelationFilter)
	}
	out := resourcegroup.Filter{
		EntityID: uuidFilter(f.Id), IsActive: f.IsActive, IsPublic: f.IsPublic, IsDefault: f.IsDefault,
		SchedulingProfileID: uuidFilter(f.SchedulingProfileId), SessionProfileID: uuidFilter(f.SessionProfileId),
		CreatedAt: timeFilter(f.CreatedAt),
	}
	var err error
	if out.Name, err = stringFilter(f.Name); err != nil {
		return out, err
	}
	if out.Description, err = stringFilter(f.Description); err != nil {
		return out, err
	}
	if out.Labels, err = labels(f.Labels); err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

func nested(list *[]gen.AdminResourceGroupFilter) ([]resourcegroup.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]resourcegroup.Filter, len(*list))
	for i, f := range *list {
		c, err := filter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func labels(f *gen.EntityLabelRelationFilter) (*query.EntityLabelRelationFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &query.EntityLabelRelationFilter{Exists: f.Exists}
	var err error
	if out.Some, err = labelFilter(f.Some); err != nil {
		return nil, err
	}
	if out.Every, err = labelFilter(f.Every); err != nil {
		return nil, err
	}
	if out.None, err = labelFilter(f.None); err != nil {
		return nil, err
	}
	return out, nil
}

func labelFilter(f *gen.EntityLabelFilter) (*query.EntityLabelFilter, error) {
	if f == nil {
		return nil, nil
	}
	out := &query.EntityLabelFilter{
		EntityID: uuidFilter(f.EntityId), FieldID: uuidFilter(f.Id),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	var err error
	if out.Key, err = stringFilter(f.Key); err != nil {
		return nil, err
	}
	if out.Value, err = stringFilter(f.Value); err != nil {
		return nil, err
	}
	if out.EntityType, err = stringFilter(f.EntityType); err != nil {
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
		return nil, resourcegroupapi.InvalidFilter(resourcegroupapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}
