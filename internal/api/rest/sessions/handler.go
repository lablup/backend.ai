package sessionsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	recipes   recipeapi.RevisionReader
	ops       sessionapi.Ops
	checks    sessionapi.SessionCheckLister
	export    *exportapi.Exporter
	ingresses IngressReader
}

// Stores are the stores the handler reads: the sessions and the idle checks of a session.
type Stores struct {
	Sessions sessionapi.Ops
	// Recipes reads the recipes the sessions started from.
	Recipes      recipeapi.RevisionReader
	IdleCheckers sessionapi.SessionCheckLister
	// Export holds the limits of the CSV exports.
	Export *exportapi.Exporter
	// Ingresses reads the ingresses of the apps of the app requests.
	Ingresses IngressReader
}

// IngressReader reads ingresses with the READ of each: one the caller may not read is in
// Failed.
type IngressReader interface {
	BulkGetIngresses(ctx context.Context, ids []ingress.IngressID) (query.Partial[ingress.IngressID, ingressfrontend.Ingress], error)
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, st Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{recipes: st.Recipes, ops: st.Sessions, checks: st.IdleCheckers, export: st.Export, ingresses: st.Ingresses}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// modelUUID is the id of a device model in a response, nil for none.
func modelUUID(id *devicemodelentity.DeviceModelID) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	out := id.UUID()
	return &out
}

func sessionID(id openapi_types.UUID) entity.SessionID { return entity.NewID[entity.SessionKind](id) }

// CreateSession creates a session.
func (h *Handler) CreateSession(ctx context.Context, req gen.CreateSessionRequestObject) (gen.CreateSessionResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	s, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.CreateSession201JSONResponse(out), nil
}

// GetSession reads one session.
func (h *Handler) GetSession(ctx context.Context, req gen.GetSessionRequestObject) (gen.GetSessionResponseObject, error) {
	s, err := h.ops.Get(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.GetSession200JSONResponse(out), nil
}

// UpdateSession changes the name, the tag and the tier.
func (h *Handler) UpdateSession(ctx context.Context, req gen.UpdateSessionRequestObject) (gen.UpdateSessionResponseObject, error) {
	s, err := h.ops.Update(ctx, sessionID(req.SessionId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.UpdateSession200JSONResponse(out), nil
}

// TerminateSession requests the end of a session.
func (h *Handler) TerminateSession(ctx context.Context, req gen.TerminateSessionRequestObject) (gen.TerminateSessionResponseObject, error) {
	force := req.Body != nil && req.Body.Force != nil && *req.Body.Force
	s, err := h.ops.Terminate(ctx, session.TerminateRequest{ID: sessionID(req.SessionId), Force: force})
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.TerminateSession202JSONResponse(out), nil
}

// PartialBulkTerminateSession requests the end of each session of the body.
func (h *Handler) PartialBulkTerminateSession(ctx context.Context, req gen.PartialBulkTerminateSessionRequestObject) (gen.PartialBulkTerminateSessionResponseObject, error) {
	force := req.Body.Force != nil && *req.Body.Force
	items := make([]session.TerminateRequest, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		items[i] = session.TerminateRequest{ID: sessionID(id), Force: force}
	}
	res, err := h.ops.PartialBulkTerminate(ctx, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkSessionPayload{Successes: make([]gen.Session, 0, len(res.Successes)), Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	rs, err := h.responses(ctx, res.Successes)
	if err != nil {
		return nil, err
	}
	out.Successes = append(out.Successes, rs...)
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: failureMessage(f.Err)})
	}
	return gen.PartialBulkTerminateSession202JSONResponse(out), nil
}

// AdminSearchSessions reads one page of sessions.
func (h *Handler) AdminSearchSessions(ctx context.Context, req gen.AdminSearchSessionsRequestObject) (gen.AdminSearchSessionsResponseObject, error) {
	var in session.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	page, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchSessions200JSONResponse(page), nil
}

// ScopedSearchSessions reads one page of the sessions of the domains, projects and users of the scope.
func (h *Handler) ScopedSearchSessions(ctx context.Context, req gen.ScopedSearchSessionsRequestObject) (gen.ScopedSearchSessionsResponseObject, error) {
	b := req.Body
	scopes, err := scopes(b.Scope)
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
	page, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchSessions200JSONResponse(page), nil
}

// MySearchSessions reads one page of the sessions of the caller.
func (h *Handler) MySearchSessions(ctx context.Context, req gen.MySearchSessionsRequestObject) (gen.MySearchSessionsResponseObject, error) {
	var in session.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = scopedFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	page, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.MySearchSessions200JSONResponse(page), nil
}

// SearchKernelGroupsOfSession reads one page of the kernel groups of a session.
func (h *Handler) SearchKernelGroupsOfSession(ctx context.Context, req gen.SearchKernelGroupsOfSessionRequestObject) (gen.SearchKernelGroupsOfSessionResponseObject, error) {
	q, err := kernelGroupQuery(req.Body)
	if err != nil {
		return nil, err
	}
	groups, err := h.ops.KernelGroups(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	res := session.SelectKernelGroups(groups, q)
	out := gen.KernelGroupPage{Items: make([]gen.KernelGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, g := range res.Items {
		out.Items = append(out.Items, kernelGroupResponse(g))
	}
	return gen.SearchKernelGroupsOfSession200JSONResponse(out), nil
}

// SearchKernelsOfSession reads one page of the kernels of a session.
func (h *Handler) SearchKernelsOfSession(ctx context.Context, req gen.SearchKernelsOfSessionRequestObject) (gen.SearchKernelsOfSessionResponseObject, error) {
	q, err := kernelQuery(req.Body)
	if err != nil {
		return nil, err
	}
	kernels, err := h.ops.Kernels(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	res := session.SelectKernels(kernels, q)
	out := gen.KernelPage{Items: make([]gen.Kernel, 0, len(res.Items)), TotalCount: res.Total}
	for _, k := range res.Items {
		out.Items = append(out.Items, kernelResponse(k))
	}
	return gen.SearchKernelsOfSession200JSONResponse(out), nil
}

// ComputeSchedule decides whether each kernel of a session that would be created fits the
// agents of the resource group, without creating it.
func (h *Handler) ComputeSchedule(ctx context.Context, req gen.ComputeScheduleRequestObject) (gen.ComputeScheduleResponseObject, error) {
	in, err := computeInput(*req.Body)
	if err != nil {
		return nil, err
	}
	fits, err := h.ops.ComputeSchedule(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ComputeSchedulePayload{Results: make([]gen.ComputeScheduleKernelResult, len(fits))}
	for i, f := range fits {
		out.Results[i] = gen.ComputeScheduleKernelResult{
			RequestedSlots: slotQuantities(f.Resources), RequestedArchitecture: f.Architecture, Success: f.Success,
			DeviceModelId: modelUUID(f.DeviceModelID),
		}
		if !f.Success {
			reduction := slotQuantities(f.RequiredReduction)
			out.Results[i].ReasonHint = &gen.UnschedulableReasonHint{}
			if len(reduction) > 0 {
				out.Results[i].ReasonHint.RequiredReduction = &reduction
			}
			if len(f.RequiredDeviceReduction) > 0 {
				devices := make([]gen.DeviceModelReduction, len(f.RequiredDeviceReduction))
				for j, d := range f.RequiredDeviceReduction {
					devices[j] = gen.DeviceModelReduction{DeviceModelId: modelUUID(d.DeviceModelID), Count: int(d.Devices)}
				}
				out.Results[i].ReasonHint.RequiredDeviceReduction = &devices
			}
		}
	}
	return gen.ComputeSchedule200JSONResponse(out), nil
}

func computeInput(b gen.ComputeScheduleInput) (session.ComputeInput, error) {
	mode, err := createClusterMode(b.ClusterMode)
	if err != nil {
		return session.ComputeInput{}, err
	}
	in := session.ComputeInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId),
		ClusterMode: mode, DesignatedAgents: uuids[entity.AgentKind](b.DesignatedAgentIds),
		Kernels: make([]session.ComputeKernel, len(b.Kernels)),
	}
	if b.AgentSelectionPolicy != nil {
		p, err := agentSelectionPolicy(*b.AgentSelectionPolicy)
		if err != nil {
			return in, err
		}
		in.AgentSelectionPolicy = &p
	}
	for i, k := range b.Kernels {
		in.Kernels[i].ImageID = idPtr[entity.ImageKind](k.ImageId)
		in.Kernels[i].DeviceModelID = idPtr[devicemodelentity.Kind](k.DeviceModelId)
		if k.Resources != nil {
			for _, r := range *k.Resources {
				in.Kernels[i].Resources = append(in.Kernels[i].Resources, session.SlotInput{SlotName: r.SlotName, Quantity: r.Quantity})
			}
		}
	}
	return in, nil
}

func slotQuantities(in []session.SlotInput) []gen.ResourceSlotQuantity {
	out := make([]gen.ResourceSlotQuantity, len(in))
	for i, r := range in {
		out[i] = gen.ResourceSlotQuantity{SlotName: r.SlotName, Quantity: r.Quantity}
	}
	return out
}

// StartSession requests the start of a stopped interactive session.
func (h *Handler) StartSession(ctx context.Context, req gen.StartSessionRequestObject) (gen.StartSessionResponseObject, error) {
	v, err := h.ops.Start(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, v)
	if err != nil {
		return nil, err
	}
	return gen.StartSession202JSONResponse(out), nil
}

// StopSession requests the stop of an interactive session.
func (h *Handler) StopSession(ctx context.Context, req gen.StopSessionRequestObject) (gen.StopSessionResponseObject, error) {
	v, err := h.ops.Stop(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, v)
	if err != nil {
		return nil, err
	}
	return gen.StopSession202JSONResponse(out), nil
}

// StartSessionApp records a request to start an app of a running session.
func (h *Handler) StartSessionApp(ctx context.Context, req gen.StartSessionAppRequestObject) (gen.StartSessionAppResponseObject, error) {
	v, err := h.ops.StartApp(ctx, sessionID(req.SessionId), startAppInput(*req.Body))
	if err != nil {
		return nil, err
	}
	out, err := h.appRequestResponses(ctx, []session.AppRequest{v})
	if err != nil {
		return nil, err
	}
	return gen.StartSessionApp202JSONResponse(out[0]), nil
}

// StopSessionApp records a request to stop an app of a running session.
func (h *Handler) StopSessionApp(ctx context.Context, req gen.StopSessionAppRequestObject) (gen.StopSessionAppResponseObject, error) {
	v, err := h.ops.StopApp(ctx, sessionID(req.SessionId), req.Body.Name)
	if err != nil {
		return nil, err
	}
	out, err := h.appRequestResponses(ctx, []session.AppRequest{v})
	if err != nil {
		return nil, err
	}
	return gen.StopSessionApp202JSONResponse(out[0]), nil
}

// GetSessionAppRequest reads one request to start or stop an app.
func (h *Handler) GetSessionAppRequest(ctx context.Context, req gen.GetSessionAppRequestRequestObject) (gen.GetSessionAppRequestResponseObject, error) {
	v, err := h.ops.GetAppRequest(ctx, entity.NewFieldID[session.AppRequestKind](req.SessionAppRequestId))
	if err != nil {
		return nil, err
	}
	out, err := h.appRequestResponses(ctx, []session.AppRequest{v})
	if err != nil {
		return nil, err
	}
	return gen.GetSessionAppRequest200JSONResponse(out[0]), nil
}

// SearchSessionAppRequestsOfSession reads one page of the requests of the apps of a session, the
// path of `Session.appRequests`.
func (h *Handler) SearchSessionAppRequestsOfSession(ctx context.Context, req gen.SearchSessionAppRequestsOfSessionRequestObject) (gen.SearchSessionAppRequestsOfSessionResponseObject, error) {
	in, err := appRequestSearchInput(req.Body)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ListAppRequests(ctx, sessionID(req.SessionId), in)
	if err != nil {
		return nil, err
	}
	items, err := h.appRequestResponses(ctx, res.Items)
	if err != nil {
		return nil, err
	}
	return gen.SearchSessionAppRequestsOfSession200JSONResponse(gen.SessionAppRequestPage{Items: items, TotalCount: res.Total}), nil
}

// PartialBulkCreateSession creates each session of the body; a session that fails is in failed.
func (h *Handler) PartialBulkCreateSession(ctx context.Context, req gen.PartialBulkCreateSessionRequestObject) (gen.PartialBulkCreateSessionResponseObject, error) {
	items := make([]sessionapi.CreateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i].Input, items[i].Err = createInput(it)
	}
	res, err := sessionapi.PartialBulkCreate(ctx, h.ops, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkCreateSessionPayload{Failed: make([]gen.PartialBulkCreateFailure, 0, len(res.Failed))}
	if out.Successes, err = h.responses(ctx, res.Successes); err != nil {
		return nil, err
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkCreateFailure{Index: f.ID, Message: failureMessage(f.Err)})
	}
	return gen.PartialBulkCreateSession200JSONResponse(out), nil
}

// SearchSessionIdleChecksOfSession reads one page of the idle checks of a session, the path of
// `Session.idleChecks`.
func (h *Handler) SearchSessionIdleChecksOfSession(ctx context.Context, req gen.SearchSessionIdleChecksOfSessionRequestObject) (gen.SearchSessionIdleChecksOfSessionResponseObject, error) {
	var limit, offset *int
	if b := req.Body; b != nil {
		limit, offset = b.Limit, b.Offset
	}
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	res, err := sessionapi.IdleChecksOf(ctx, h.checks, idlechecker.SessionCheckListInput{Sessions: []entity.SessionID{sessionID(req.SessionId)}, Page: page})
	if err != nil {
		return nil, err
	}
	out := gen.SessionIdleCheckPage{Items: make([]gen.SessionIdleCheck, 0, len(res.Items)), TotalCount: res.Total}
	for _, c := range res.Items {
		out.Items = append(out.Items, idleCheckResponse(c))
	}
	return gen.SearchSessionIdleChecksOfSession200JSONResponse(out), nil
}

func (h *Handler) page(ctx context.Context, res query.Result[session.Session]) (gen.SessionPage, error) {
	out := gen.SessionPage{Items: make([]gen.Session, 0, len(res.Items)), TotalCount: res.Total}
	rs, err := h.responses(ctx, res.Items)
	if err != nil {
		return out, err
	}
	out.Items = append(out.Items, rs...)
	return out, nil
}

func searchInput(limit, offset *int, orderBy *[]gen.SessionOrderBy) (session.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return session.SearchInput{}, err
	}
	in := session.SearchInput{Page: page}
	if orderBy != nil {
		if in.Order, err = orders(*orderBy); err != nil {
			return in, err
		}
	}
	return in, nil
}
