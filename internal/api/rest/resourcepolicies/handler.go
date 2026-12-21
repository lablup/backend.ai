package resourcepoliciesrest

import (
	"context"
	"net/http"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/api/resourcepolicyapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/resourcepolicies/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops         resourcepolicyapi.Ops
	assignments Assignments
}

// Assignments runs the replace of the resource group assignments of the domains, the projects
// and the users.
type Assignments struct {
	Domains  resourcegroupapi.AssignmentOps[entity.DomainKind]
	Projects resourcegroupapi.AssignmentOps[entity.ProjectKind]
	Users    resourcegroupapi.AssignmentOps[entity.UserKind]
}

// Deps is what Mount serves: the operations of the resource policy and the replace of the
// resource group assignments.
type Deps struct {
	Policies    resourcepolicyapi.Ops
	Assignments Assignments
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, d Deps, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: d.Policies, assignments: d.Assignments},
		[]gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  problem.RequestError,
			ResponseErrorHandlerFunc: problem.ResponseError,
		})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateResourcePolicy creates a resource policy.
func (h *Handler) AdminCreateResourcePolicy(ctx context.Context, req gen.AdminCreateResourcePolicyRequestObject) (gen.AdminCreateResourcePolicyResponseObject, error) {
	if req.Body.TotalResourceSlots == nil {
		return nil, resourcepolicyapi.InvalidInput(errcode.Create, "total_resource_slots is required")
	}
	v, err := h.ops.Create(ctx, createInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateResourcePolicy201JSONResponse(response(v)), nil
}

// GetResourcePolicy reads one resource policy.
func (h *Handler) GetResourcePolicy(ctx context.Context, req gen.GetResourcePolicyRequestObject) (gen.GetResourcePolicyResponseObject, error) {
	v, err := h.ops.Get(ctx, policyID(req.ResourcePolicyId))
	if err != nil {
		return nil, err
	}
	return gen.GetResourcePolicy200JSONResponse(response(v)), nil
}

// AdminSearchResourcePolicies reads one page of resource policies.
func (h *Handler) AdminSearchResourcePolicies(ctx context.Context, req gen.AdminSearchResourcePoliciesRequestObject) (gen.AdminSearchResourcePoliciesResponseObject, error) {
	var in resourcepolicy.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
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
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchResourcePolicies200JSONResponse(page(res)), nil
}

// ScopedSearchResourcePolicies reads one page of the resource policies of the users, projects
// and domains of the scope.
func (h *Handler) ScopedSearchResourcePolicies(ctx context.Context, req gen.ScopedSearchResourcePoliciesRequestObject) (gen.ScopedSearchResourcePoliciesResponseObject, error) {
	b := req.Body
	var in resourcepolicy.SearchInput
	var err error
	in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes(b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchResourcePolicies200JSONResponse(page(res)), nil
}

// AdminAggregateResourcePolicies counts the resource policies.
func (h *Handler) AdminAggregateResourcePolicies(ctx context.Context, req gen.AdminAggregateResourcePoliciesRequestObject) (gen.AdminAggregateResourcePoliciesResponseObject, error) {
	var in resourcepolicy.AggregateInput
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
	return gen.AdminAggregateResourcePolicies200JSONResponse(gen.ResourcePolicyAggregate{
		Total: gen.ResourcePolicyAggregateValues{Count: res.Total.Count},
	}), nil
}

// UpdateResourcePolicy changes the fields sent.
func (h *Handler) UpdateResourcePolicy(ctx context.Context, req gen.UpdateResourcePolicyRequestObject) (gen.UpdateResourcePolicyResponseObject, error) {
	v, err := h.ops.Update(ctx, policyID(req.ResourcePolicyId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateResourcePolicy200JSONResponse(response(v)), nil
}

// PurgeResourcePolicy deletes a resource policy.
func (h *Handler) PurgeResourcePolicy(ctx context.Context, req gen.PurgeResourcePolicyRequestObject) (gen.PurgeResourcePolicyResponseObject, error) {
	v, err := h.ops.Purge(ctx, policyID(req.ResourcePolicyId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeResourcePolicy200JSONResponse(response(v)), nil
}

// PartialBulkUpdateResourcePolicy updates each resource policy of the items.
func (h *Handler) PartialBulkUpdateResourcePolicy(ctx context.Context, req gen.PartialBulkUpdateResourcePolicyRequestObject) (gen.PartialBulkUpdateResourcePolicyResponseObject, error) {
	items := make([]resourcepolicy.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = resourcepolicy.UpdateItem{ID: policyID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateResourcePolicy200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeResourcePolicy deletes each resource policy of the ids.
func (h *Handler) PartialBulkPurgeResourcePolicy(ctx context.Context, req gen.PartialBulkPurgeResourcePolicyRequestObject) (gen.PartialBulkPurgeResourcePolicyResponseObject, error) {
	ids := make([]entity.ResourcePolicyID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = policyID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeResourcePolicy200JSONResponse(payload(res)), nil
}

func policyID(id openapi_types.UUID) entity.ResourcePolicyID {
	return entity.NewID[entity.ResourcePolicyKind](id)
}

func limits(in []gen.ResourceLimitInput) []resourcepolicy.Limit {
	out := make([]resourcepolicy.Limit, len(in))
	for i, l := range in {
		out[i] = resourcepolicy.Limit{SlotName: l.SlotName, Quantity: l.Quantity}
	}
	return out
}

func mode(m *gen.DefaultForUnspecified) *resourcepolicy.DefaultForUnspecified {
	if m == nil {
		return nil
	}
	v := resourcepolicy.DefaultForUnspecified(strings.ToUpper(string(*m)))
	return &v
}

func createInput(b gen.CreateResourcePolicyInput) resourcepolicy.CreateInput {
	in := resourcepolicy.CreateInput{
		Name: b.Name, DefaultForUnspecified: mode(b.DefaultForUnspecified), TotalResourceSlots: limits(b.TotalResourceSlots),
		AllowSudo: b.AllowSudo,
		Counts: resourcepolicy.Counts{
			MaxConcurrentSessions: b.MaxConcurrentSessions, MaxConcurrentSftpSessions: b.MaxConcurrentSftpSessions,
			MaxContainersPerSession: b.MaxContainersPerSession, MaxPendingSessionCount: b.MaxPendingSessionCount,
			MaxTier: b.MaxTier, ContainerUidMin: b.ContainerUidMin, ContainerUidMax: b.ContainerUidMax,
			MaxSessionCountPerModelSession: b.MaxSessionCountPerModelSession, MaxCustomizedImageCount: b.MaxCustomizedImageCount,
			MaxConcurrentLogins: b.MaxConcurrentLogins, MaxNetworkCount: b.MaxNetworkCount,
		},
	}
	if b.MaxPendingSessionResourceSlots != nil {
		in.MaxPendingSessionResourceSlots = limits(*b.MaxPendingSessionResourceSlots)
	}
	return in
}

// updateInput converts an update body: a field left out stays, a nullable limit sent as null is
// cleared, and a list of slots replaces the list of the policy.
func updateInput(b gen.UpdateResourcePolicyInput) resourcepolicy.UpdateInput {
	in := resourcepolicy.UpdateInput{
		DefaultForUnspecified: mode(b.DefaultForUnspecified),
		MaxConcurrentSessions: b.MaxConcurrentSessions, MaxConcurrentSftpSessions: b.MaxConcurrentSftpSessions,
		MaxContainersPerSession: b.MaxContainersPerSession, MaxPendingSessionCount: b.MaxPendingSessionCount,
		MaxTier: b.MaxTier, AllowSudo: b.AllowSudo, ContainerUidMin: b.ContainerUidMin, ContainerUidMax: b.ContainerUidMax,
		MaxSessionCountPerModelSession: b.MaxSessionCountPerModelSession, MaxCustomizedImageCount: b.MaxCustomizedImageCount,
		MaxConcurrentLogins: b.MaxConcurrentLogins, MaxNetworkCount: b.MaxNetworkCount,
	}
	if b.IsUserDefault != nil {
		in.IsUserDefault = patch.Set(*b.IsUserDefault)
	}
	if b.IsProjectDefault != nil {
		in.IsProjectDefault = patch.Set(*b.IsProjectDefault)
	}
	if b.TotalResourceSlots != nil {
		list := limits(*b.TotalResourceSlots)
		in.TotalResourceSlots = &list
	}
	switch {
	case b.MaxPendingSessionResourceSlots.IsNull():
		in.MaxPendingSessionResourceSlots = patch.Null[[]resourcepolicy.Limit]()
	case b.MaxPendingSessionResourceSlots.IsSet():
		list, _ := b.MaxPendingSessionResourceSlots.Get()
		in.MaxPendingSessionResourceSlots = patch.Set(limits(list))
	}
	return in
}

func response(v resourcepolicy.ResourcePolicy) gen.ResourcePolicy {
	out := gen.ResourcePolicy{
		Id: v.ID.UUID(), Name: v.Name, DefaultForUnspecified: gen.DefaultForUnspecified(strings.ToLower(string(v.DefaultForUnspecified))),
		IsUserDefault: v.IsUserDefault, IsProjectDefault: v.IsProjectDefault,
		TotalResourceSlots:    responseLimits(v.TotalResourceSlots),
		AllowSudo:             v.AllowSudo,
		MaxConcurrentSessions: v.MaxConcurrentSessions, MaxConcurrentSftpSessions: v.MaxConcurrentSftpSessions,
		MaxContainersPerSession: v.MaxContainersPerSession, MaxPendingSessionCount: v.MaxPendingSessionCount,
		MaxTier: v.MaxTier, ContainerUidMin: v.ContainerUidMin, ContainerUidMax: v.ContainerUidMax,
		MaxSessionCountPerModelSession: v.MaxSessionCountPerModelSession, MaxCustomizedImageCount: v.MaxCustomizedImageCount,
		MaxConcurrentLogins: v.MaxConcurrentLogins, MaxNetworkCount: v.MaxNetworkCount,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.MaxPendingSessionResourceSlots != nil {
		list := responseLimits(v.MaxPendingSessionResourceSlots)
		out.MaxPendingSessionResourceSlots = &list
	}
	return out
}

func responseLimits(in []resourcepolicy.Limit) []gen.ResourceLimit {
	out := make([]gen.ResourceLimit, len(in))
	for i, l := range in {
		out[i] = gen.ResourceLimit{SlotName: l.SlotName, Quantity: l.Quantity}
	}
	return out
}

func page(res query.Result[resourcepolicy.ResourcePolicy]) gen.ResourcePolicyPage {
	out := gen.ResourcePolicyPage{Items: make([]gen.ResourcePolicy, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]) gen.PartialBulkResourcePolicyPayload {
	out := gen.PartialBulkResourcePolicyPayload{
		Successes: make([]gen.ResourcePolicy, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: resourcepolicyapi.FailureMessage(f.Err)})
	}
	return out
}

func scopes(s gen.ResourcePolicyScope) []resourcepolicy.Scope {
	var out []resourcepolicy.Scope
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out = append(out, resourcepolicy.UserScope(entity.NewID[entity.UserKind](id)))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, resourcepolicy.ProjectScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, resourcepolicy.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	return out
}

func orders(keys []gen.ResourcePolicyOrderBy) ([]query.Order[resourcepolicy.OrderField], error) {
	out := make([]query.Order[resourcepolicy.OrderField], 0, len(keys))
	for _, k := range keys {
		var field resourcepolicy.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = resourcepolicy.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = resourcepolicy.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(resourcepolicyapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[resourcepolicy.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func baseFilter(f gen.ResourcePolicyFilter) resourcepolicy.Filter {
	return resourcepolicy.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), Name: restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), AllowSudo: f.AllowSudo,
		MaxConcurrentSessions:          restfilter.Int((*restfilter.IntInput)(f.MaxConcurrentSessions)),
		MaxConcurrentSftpSessions:      restfilter.Int((*restfilter.IntInput)(f.MaxConcurrentSftpSessions)),
		MaxContainersPerSession:        restfilter.Int((*restfilter.IntInput)(f.MaxContainersPerSession)),
		MaxPendingSessionCount:         restfilter.Int((*restfilter.IntInput)(f.MaxPendingSessionCount)),
		MaxTier:                        restfilter.Int((*restfilter.IntInput)(f.MaxTier)),
		ContainerUidMin:                restfilter.Int((*restfilter.IntInput)(f.ContainerUidMin)),
		ContainerUidMax:                restfilter.Int((*restfilter.IntInput)(f.ContainerUidMax)),
		MaxSessionCountPerModelSession: restfilter.Int((*restfilter.IntInput)(f.MaxSessionCountPerModelSession)),
		MaxCustomizedImageCount:        restfilter.Int((*restfilter.IntInput)(f.MaxCustomizedImageCount)),
		MaxConcurrentLogins:            restfilter.Int((*restfilter.IntInput)(f.MaxConcurrentLogins)),
		MaxNetworkCount:                restfilter.Int((*restfilter.IntInput)(f.MaxNetworkCount)),
	}
}

func adminFilter(f gen.AdminResourcePolicyFilter) (resourcepolicy.Filter, error) {
	out := baseFilter(gen.ResourcePolicyFilter{
		AllowSudo: f.AllowSudo, ContainerUidMax: f.ContainerUidMax, ContainerUidMin: f.ContainerUidMin, CreatedAt: f.CreatedAt, Id: f.Id,
		MaxConcurrentLogins: f.MaxConcurrentLogins, MaxConcurrentSessions: f.MaxConcurrentSessions,
		MaxConcurrentSftpSessions: f.MaxConcurrentSftpSessions, MaxContainersPerSession: f.MaxContainersPerSession,
		MaxCustomizedImageCount: f.MaxCustomizedImageCount, MaxNetworkCount: f.MaxNetworkCount,
		MaxPendingSessionCount: f.MaxPendingSessionCount, MaxSessionCountPerModelSession: f.MaxSessionCountPerModelSession,
		MaxTier: f.MaxTier, Name: f.Name,
	})
	out.Labels = labels(f.Labels)
	var err error
	if err = relationFilters(&out, f.Users, f.Projects, f.Domains); err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, adminFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, adminFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, adminFilter)
	return out, err
}

func scopedFilter(f gen.ScopedResourcePolicyFilter) (resourcepolicy.Filter, error) {
	out := baseFilter(gen.ResourcePolicyFilter{
		AllowSudo: f.AllowSudo, ContainerUidMax: f.ContainerUidMax, ContainerUidMin: f.ContainerUidMin, CreatedAt: f.CreatedAt, Id: f.Id,
		MaxConcurrentLogins: f.MaxConcurrentLogins, MaxConcurrentSessions: f.MaxConcurrentSessions,
		MaxConcurrentSftpSessions: f.MaxConcurrentSftpSessions, MaxContainersPerSession: f.MaxContainersPerSession,
		MaxCustomizedImageCount: f.MaxCustomizedImageCount, MaxNetworkCount: f.MaxNetworkCount,
		MaxPendingSessionCount: f.MaxPendingSessionCount, MaxSessionCountPerModelSession: f.MaxSessionCountPerModelSession,
		MaxTier: f.MaxTier, Name: f.Name,
	})
	out.Labels = labels(f.Labels)
	var err error
	if err = relationFilters(&out, f.Users, f.Projects, f.Domains); err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, scopedFilter)
	return out, err
}

func nested[F any](list *[]F, convert func(F) (resourcepolicy.Filter, error)) ([]resourcepolicy.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]resourcepolicy.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// labels converts the labels filter with the shared converter.
func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Some: labelInput(f.Some), Every: labelInput(f.Every), None: labelInput(f.None), Exists: f.Exists,
	})
}

func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
}
