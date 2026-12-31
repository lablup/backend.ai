package ingressfrontendsrest

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/ingressfrontendapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/ingressfrontends/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops ingressfrontendapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops ingressfrontendapi.Ops, v *validate.Validator) {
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

// CreateDeploymentIngress creates an ingress of a deployment with its ingress frontends.
func (h *Handler) CreateDeploymentIngress(ctx context.Context, req gen.CreateDeploymentIngressRequestObject) (gen.CreateDeploymentIngressResponseObject, error) {
	in := ingressfrontend.CreateIngressInput{
		DeploymentID: entity.NewID[entity.DeploymentKind](req.DeploymentId), TargetPort: req.Body.TargetPort,
		Frontends: make([]ingressfrontend.CreateInput, 0, len(req.Body.Frontends)),
	}
	for _, f := range req.Body.Frontends {
		in.Frontends = append(in.Frontends, createInput(f))
	}
	v, err := h.ops.CreateIngress(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateDeploymentIngress201JSONResponse(ingressResponse(v)), nil
}

// CreateSessionIngress creates an ingress of an app of a session with its ingress frontends.
func (h *Handler) CreateSessionIngress(ctx context.Context, req gen.CreateSessionIngressRequestObject) (gen.CreateSessionIngressResponseObject, error) {
	in := ingressfrontend.CreateSessionIngressInput{SessionID: entity.NewID[entity.SessionKind](req.SessionId), AppName: req.Body.AppName}
	if list := req.Body.Frontends; list != nil {
		in.Frontends = make([]ingressfrontend.CreateInput, 0, len(*list))
		for _, f := range *list {
			in.Frontends = append(in.Frontends, createInput(f))
		}
	}
	v, err := h.ops.CreateSessionIngress(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateSessionIngress201JSONResponse(ingressResponse(v)), nil
}

// CreateIngressFrontend adds an ingress frontend to an ingress.
func (h *Handler) CreateIngressFrontend(ctx context.Context, req gen.CreateIngressFrontendRequestObject) (gen.CreateIngressFrontendResponseObject, error) {
	in := createInput(*req.Body)
	in.IngressID = entity.NewID[ingress.Kind](req.IngressId)
	v, err := h.ops.CreateFrontend(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateIngressFrontend201JSONResponse(response(v)), nil
}

func createInput(b gen.CreateIngressFrontendInput) ingressfrontend.CreateInput {
	in := ingressfrontend.CreateInput{
		GroupID:   entity.NewID[ingressgatewaygroupid.Kind](b.IngressGatewayGroupId),
		Subdomain: b.Subdomain, Port: b.Port,
	}
	if b.PortEnforcement != nil {
		in.Enforcement = ingressfrontend.PortEnforcement(*b.PortEnforcement)
	}
	return in
}

// UpdateIngressFrontend changes the name and port of an ingress frontend.
func (h *Handler) UpdateIngressFrontend(ctx context.Context, req gen.UpdateIngressFrontendRequestObject) (gen.UpdateIngressFrontendResponseObject, error) {
	b := req.Body
	in := ingressfrontend.UpdateInput{
		ID: entity.NewFieldID[ingressfrontendid.Kind](req.IngressFrontendId), Subdomain: b.Subdomain, Port: b.Port,
	}
	if b.PortEnforcement != nil {
		in.Enforcement = ingressfrontend.PortEnforcement(*b.PortEnforcement)
	}
	v, err := h.ops.UpdateFrontend(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateIngressFrontend200JSONResponse(response(v)), nil
}

// MoveIngressFrontend moves an ingress frontend to another ingress gateway group.
func (h *Handler) MoveIngressFrontend(ctx context.Context, req gen.MoveIngressFrontendRequestObject) (gen.MoveIngressFrontendResponseObject, error) {
	b := req.Body
	in := ingressfrontend.MoveInput{
		ID:      entity.NewFieldID[ingressfrontendid.Kind](req.IngressFrontendId),
		GroupID: entity.NewID[ingressgatewaygroupid.Kind](b.IngressGatewayGroupId), Subdomain: b.Subdomain, Port: b.Port,
	}
	if b.PortEnforcement != nil {
		in.Enforcement = ingressfrontend.PortEnforcement(*b.PortEnforcement)
	}
	v, err := h.ops.MoveFrontend(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MoveIngressFrontend200JSONResponse(response(v)), nil
}

// PurgeIngressFrontend releases an ingress frontend.
func (h *Handler) PurgeIngressFrontend(ctx context.Context, req gen.PurgeIngressFrontendRequestObject) (gen.PurgeIngressFrontendResponseObject, error) {
	v, err := h.ops.PurgeFrontend(ctx, entity.NewFieldID[ingressfrontendid.Kind](req.IngressFrontendId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeIngressFrontend202JSONResponse(response(v)), nil
}

// GetIngressFrontend reads one ingress frontend.
func (h *Handler) GetIngressFrontend(ctx context.Context, req gen.GetIngressFrontendRequestObject) (gen.GetIngressFrontendResponseObject, error) {
	v, err := h.ops.GetFrontend(ctx, entity.NewFieldID[ingressfrontendid.Kind](req.IngressFrontendId))
	if err != nil {
		return nil, err
	}
	return gen.GetIngressFrontend200JSONResponse(response(v)), nil
}

// PurgeIngress deletes an ingress.
func (h *Handler) PurgeIngress(ctx context.Context, req gen.PurgeIngressRequestObject) (gen.PurgeIngressResponseObject, error) {
	v, err := h.ops.PurgeIngress(ctx, entity.NewID[ingress.Kind](req.IngressId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeIngress202JSONResponse(ingressResponse(v)), nil
}

// GetIngress reads one ingress and its frontends.
func (h *Handler) GetIngress(ctx context.Context, req gen.GetIngressRequestObject) (gen.GetIngressResponseObject, error) {
	v, err := h.ops.GetIngress(ctx, entity.NewID[ingress.Kind](req.IngressId))
	if err != nil {
		return nil, err
	}
	return gen.GetIngress200JSONResponse(ingressResponse(v)), nil
}

// SearchIngressFrontendsOfDeployment reads one page of the ingress frontends of a deployment.
func (h *Handler) SearchIngressFrontendsOfDeployment(ctx context.Context, req gen.SearchIngressFrontendsOfDeploymentRequestObject) (gen.SearchIngressFrontendsOfDeploymentResponseObject, error) {
	var body searchBody
	if req.Body != nil {
		body = searchBody(*req.Body)
	}
	in, err := searchInput(body)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchOfTarget(ctx, deploymentTarget(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressFrontendsOfDeployment200JSONResponse(page(res)), nil
}

// SearchIngressFrontendsOfSession reads one page of the ingress frontends of a session.
func (h *Handler) SearchIngressFrontendsOfSession(ctx context.Context, req gen.SearchIngressFrontendsOfSessionRequestObject) (gen.SearchIngressFrontendsOfSessionResponseObject, error) {
	var body searchBody
	if req.Body != nil {
		body = searchBody(*req.Body)
	}
	in, err := searchInput(body)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchOfTarget(ctx, sessionTarget(req.SessionId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressFrontendsOfSession200JSONResponse(page(res)), nil
}

// SearchIngressFrontendsOfProject reads one page of the ingress frontends of a project.
func (h *Handler) SearchIngressFrontendsOfProject(ctx context.Context, req gen.SearchIngressFrontendsOfProjectRequestObject) (gen.SearchIngressFrontendsOfProjectResponseObject, error) {
	var body searchBody
	if req.Body != nil {
		body = searchBody(*req.Body)
	}
	in, err := searchInput(body)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchOfProject(ctx, entity.NewID[entity.ProjectKind](req.ProjectId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressFrontendsOfProject200JSONResponse(page(res)), nil
}

// SearchIngressFrontendsOfIngressGatewayGroup reads one page of the ingress frontends of an ingress gateway
// group.
func (h *Handler) SearchIngressFrontendsOfIngressGatewayGroup(ctx context.Context, req gen.SearchIngressFrontendsOfIngressGatewayGroupRequestObject) (gen.SearchIngressFrontendsOfIngressGatewayGroupResponseObject, error) {
	var body searchBody
	if req.Body != nil {
		body = searchBody(*req.Body)
	}
	in, err := searchInput(body)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchOfGroup(ctx, entity.NewID[ingressgatewaygroupid.Kind](req.IngressGatewayGroupId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressFrontendsOfIngressGatewayGroup200JSONResponse(page(res)), nil
}

func deploymentTarget(id uuid.UUID) entity.RuntimeID {
	return entity.NewID[entity.DeploymentKind](id).Runtime()
}

func sessionTarget(id uuid.UUID) entity.RuntimeID {
	return entity.NewID[entity.SessionKind](id).Runtime()
}

// searchBody is the body of the searches.
type searchBody struct {
	Filter  *gen.IngressFrontendFilter    `json:"filter,omitempty"`
	Limit   *int                          `json:"limit,omitempty"`
	Offset  *int                          `json:"offset,omitempty"`
	OrderBy *[]gen.IngressFrontendOrderBy `json:"order_by,omitempty" validate:"omitnil,min=1,dive"`
}

func searchInput(b searchBody) (ingressfrontend.SearchInput, error) {
	var in ingressfrontend.SearchInput
	p, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return in, err
		}
	}
	if b.Filter != nil {
		in.Filter, err = filter(*b.Filter)
	}
	return in, err
}

func filter(f gen.IngressFrontendFilter) (ingressfrontend.Filter, error) {
	out := ingressfrontend.Filter{
		ID:                    restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		IngressGatewayGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.IngressGatewayGroupId)),
		Subdomain:             restfilter.String((*restfilter.StringInput)(f.Subdomain)),
		Port:                  restfilter.Int((*restfilter.IntInput)(f.Port)),
		CreatedAt:             restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		EntityType:            restfilter.String((*restfilter.StringInput)(f.EntityType)),
	}
	var err error
	if f.State != nil {
		out.State, err = restfilter.EnumFilter[gen.IngressFrontendState, ingressfrontend.State](ingressfrontendapi.InvalidFilter, (*restfilter.EnumInput[gen.IngressFrontendState])(f.State))
	}
	if err == nil && f.IngressGatewayGroupPurpose != nil {
		out.IngressGatewayGroupPurpose, err = restfilter.EnumFilter[gen.IngressGatewayGroupPurpose, ingressfrontend.GroupPurpose](ingressfrontendapi.InvalidFilter, (*restfilter.EnumInput[gen.IngressGatewayGroupPurpose])(f.IngressGatewayGroupPurpose))
	}
	return out, err
}

func orders(keys []gen.IngressFrontendOrderBy) ([]query.Order[ingressfrontend.OrderField], error) {
	out := make([]query.Order[ingressfrontend.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressfrontend.OrderField
			dir   *gen.OrderDirection
		}{
			{ingressfrontend.OrderCreatedAt, k.CreatedAt}, {ingressfrontend.OrderSubdomain, k.Subdomain},
			{ingressfrontend.OrderPort, k.Port}, {ingressfrontend.OrderState, k.State},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(ingressfrontendapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[ingressfrontend.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

func page(res query.Result[ingressfrontend.FrontendInfo]) gen.IngressFrontendPage {
	out := gen.IngressFrontendPage{Items: make([]gen.IngressFrontend, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func response(v ingressfrontend.FrontendInfo) gen.IngressFrontend {
	out := gen.IngressFrontend{
		Id:                         v.ID.UUID(),
		IngressId:                  v.IngressID.UUID(),
		EntityType:                 string(v.Target.Type),
		EntityId:                   v.Target.UUID,
		AppName:                    v.AppName,
		TargetPort:                 v.TargetPort,
		IngressGatewayGroupId:      v.Group.ID.UUID(),
		IngressGatewayGroupName:    v.Group.Name,
		IngressGatewayGroupPurpose: gen.IngressGatewayGroupPurpose(v.Group.Purpose),
		IngressGatewayGroupNetwork: gen.IngressGatewayGroupNetwork(v.Group.Network),
		Subdomain:                  v.Subdomain,
		Port:                       v.Port,
		Url:                        v.URL,
		State:                      gen.IngressFrontendState(v.State),
		FailureReason:              v.FailureReason,
		ChangedAt:                  v.ChangedAt,
		CreatedAt:                  v.CreatedAt,
		UpdatedAt:                  v.UpdatedAt,
	}
	if g := v.Gateway; g != nil {
		out.IngressGateway = &gen.IngressFrontendIngressGateway{Id: g.ID.UUID(), Kind: g.Kind, ExecutionEnvironmentId: g.EnvironmentID.UUID()}
	}
	if p := v.Previous; p != nil {
		out.PreviousAddress = &gen.IngressFrontendPreviousAddress{
			IngressGatewayGroupId: p.IngressGatewayGroupID.UUID(), IngressGatewayGroupName: p.GroupName,
			IngressGatewayGroupPurpose: gen.IngressGatewayGroupPurpose(p.Purpose), Subdomain: p.Subdomain, Port: p.Port,
		}
	}
	return out
}
