package executionenvironmentsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/executionenvironmentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/executionenvironments/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops executionenvironmentapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops executionenvironmentapi.Ops, v *validate.Validator) {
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

// AdminCreateExecutionEnvironment registers an execution environment.
func (h *Handler) AdminCreateExecutionEnvironment(ctx context.Context, req gen.AdminCreateExecutionEnvironmentRequestObject) (gen.AdminCreateExecutionEnvironmentResponseObject, error) {
	b := req.Body
	dataGID, err := gid(errcode.Create, b.DataGid)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, executionenvironment.CreateInput{
		Name:            b.Name,
		Kind:            executionenvironment.Kind(b.Kind),
		APIAddress:      b.ApiAddress,
		CABundle:        b.CaBundle,
		CredentialID:    credentialID(b.CredentialId),
		Namespace:       b.Namespace,
		ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId),
		DataGID:         dataGID,
		NodePoolLabel:   b.NodePoolLabel,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateExecutionEnvironment201JSONResponse(response(v)), nil
}

// GetExecutionEnvironment reads one execution environment.
func (h *Handler) GetExecutionEnvironment(ctx context.Context, req gen.GetExecutionEnvironmentRequestObject) (gen.GetExecutionEnvironmentResponseObject, error) {
	v, err := h.ops.Get(ctx, environmentID(req.ExecutionEnvironmentId))
	if err != nil {
		return nil, err
	}
	return gen.GetExecutionEnvironment200JSONResponse(response(v)), nil
}

// AdminSearchExecutionEnvironments reads one page of execution environments.
func (h *Handler) AdminSearchExecutionEnvironments(ctx context.Context, req gen.AdminSearchExecutionEnvironmentsRequestObject) (gen.AdminSearchExecutionEnvironmentsResponseObject, error) {
	var in executionenvironment.SearchInput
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
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchExecutionEnvironments200JSONResponse(pageOf(res)), nil
}

// UpdateExecutionEnvironment changes the fields sent.
func (h *Handler) UpdateExecutionEnvironment(ctx context.Context, req gen.UpdateExecutionEnvironmentRequestObject) (gen.UpdateExecutionEnvironmentResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, environmentID(req.ExecutionEnvironmentId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateExecutionEnvironment200JSONResponse(response(v)), nil
}

// PurgeExecutionEnvironment deletes an execution environment.
func (h *Handler) PurgeExecutionEnvironment(ctx context.Context, req gen.PurgeExecutionEnvironmentRequestObject) (gen.PurgeExecutionEnvironmentResponseObject, error) {
	v, err := h.ops.Purge(ctx, environmentID(req.ExecutionEnvironmentId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeExecutionEnvironment200JSONResponse(response(v)), nil
}

func environmentID(id openapi_types.UUID) entity.ExecutionEnvironmentID {
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

func credentialID(id *openapi_types.UUID) *entity.CredentialID {
	if id == nil {
		return nil
	}
	v := entity.NewID[entity.CredentialKind](*id)
	return &v
}

func gid(op errcode.Operation, v *int) (*int32, error) {
	if v == nil {
		return nil, nil
	}
	g, err := executionenvironment.DataGID(op, *v)
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func gidPatch(v patch.Value[int]) (patch.Value[int32], error) {
	g, ok := v.Get()
	switch {
	case ok:
		n, err := executionenvironment.DataGID(errcode.Update, g)
		if err != nil {
			return patch.Omit[int32](), err
		}
		return patch.Set(n), nil
	case v.IsNull():
		return patch.Null[int32](), nil
	default:
		return patch.Omit[int32](), nil
	}
}

func updateInput(b gen.UpdateExecutionEnvironmentInput) (executionenvironment.UpdateInput, error) {
	dataGID, err := gidPatch(b.DataGid)
	if err != nil {
		return executionenvironment.UpdateInput{}, err
	}
	in := executionenvironment.UpdateInput{
		APIAddress:    b.ApiAddress,
		CABundle:      b.CaBundle,
		CredentialID:  credentialID(b.CredentialId),
		Namespace:     b.Namespace,
		DataGID:       dataGID,
		NodePoolLabel: b.NodePoolLabel,
	}
	if b.ResourceGroupId != nil {
		g := entity.NewID[entity.ResourceGroupKind](*b.ResourceGroupId)
		in.ResourceGroupID = &g
	}
	return in, nil
}

func response(v executionenvironment.ExecutionEnvironment) gen.ExecutionEnvironment {
	out := gen.ExecutionEnvironment{
		Id:              v.ID.UUID(),
		Name:            v.Name,
		Kind:            string(v.Kind),
		ApiAddress:      v.APIAddress,
		CaBundle:        v.CABundle,
		Namespace:       v.Namespace,
		ResourceGroupId: v.ResourceGroupID.UUID(),
		NodePoolLabel:   v.NodePoolLabel,
		CreatedAt:       v.CreatedAt,
		UpdatedAt:       v.UpdatedAt,
	}
	if v.CredentialID != nil {
		id := v.CredentialID.UUID()
		out.CredentialId = &id
	}
	if v.DataGID != nil {
		g := int(*v.DataGID)
		out.DataGid = &g
	}
	return out
}

func pageOf(res query.Result[executionenvironment.ExecutionEnvironment]) gen.ExecutionEnvironmentPage {
	out := gen.ExecutionEnvironmentPage{Items: make([]gen.ExecutionEnvironment, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func orders(keys []gen.ExecutionEnvironmentOrderBy) ([]query.Order[executionenvironment.OrderField], error) {
	out := make([]query.Order[executionenvironment.OrderField], 0, len(keys))
	for _, k := range keys {
		var field executionenvironment.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = executionenvironment.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = executionenvironment.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = executionenvironment.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(executionenvironmentapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[executionenvironment.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}
