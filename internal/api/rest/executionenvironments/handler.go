package executionenvironmentsrest

import (
	"context"
	"encoding/json"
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
	settings, err := settingsOf(b)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, executionenvironment.CreateInput{
		Settings:     settings,
		Name:         b.Name,
		Kind:         executionenvironment.Kind(b.Kind),
		APIAddress:   b.ApiAddress,
		CABundle:     b.CaBundle,
		CredentialID: credentialID(b.CredentialId),
		Namespace:    b.Namespace,
		DataGID:      dataGID,
		NodeLabelKey: b.NodeLabelKey,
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
	settings, err := settingsUpdate(b)
	if err != nil {
		return executionenvironment.UpdateInput{}, err
	}
	in := executionenvironment.UpdateInput{
		SettingsUpdate: settings,
		APIAddress:     b.ApiAddress,
		CABundle:       b.CaBundle,
		CredentialID:   credentialID(b.CredentialId),
		Namespace:      b.Namespace,
		DataGID:        dataGID,
		NodeLabelKey:   b.NodeLabelKey,
	}
	return in, nil
}

// settingsOf reads the GPU and Pod settings of a create body.
func settingsOf(b *gen.CreateExecutionEnvironmentInput) (executionenvironment.Settings, error) {
	s := executionenvironment.Settings{
		GPUDriver: b.GpuDriver, GPUDeviceClass: b.GpuDeviceClass, GPUMemoryCapacity: b.GpuMemoryCapacity,
		GPUModelAttribute: b.GpuModelAttribute, GPUGenerationAttribute: b.GpuGenerationAttribute, GPUUUIDAttribute: b.GpuUuidAttribute,
		EntrypointImage: b.EntrypointImage, KernelServiceAccount: b.KernelServiceAccount,
		VolumePVCPrefix: b.VolumePvcPrefix, ClusterDomain: b.ClusterDomain, GatewayNamespace: b.GatewayNamespace,
	}
	if b.DisablePodGroups != nil {
		s.DisablePodGroups = *b.DisablePodGroups
	}
	s.NetworkIsolation = b.NetworkIsolation == nil || *b.NetworkIsolation
	var err error
	if b.GpuDeviceAttributes != nil {
		s.GPUDeviceAttributes, err = stringMap(errcode.Create, "gpu_device_attributes", *b.GpuDeviceAttributes)
	}
	return s, err
}

// settingsUpdate reads the GPU and Pod settings of an update body.
func settingsUpdate(b gen.UpdateExecutionEnvironmentInput) (executionenvironment.SettingsUpdate, error) {
	u := executionenvironment.SettingsUpdate{
		GPUDriver: b.GpuDriver, GPUDeviceClass: b.GpuDeviceClass, GPUMemoryCapacity: b.GpuMemoryCapacity,
		GPUModelAttribute: b.GpuModelAttribute, GPUGenerationAttribute: b.GpuGenerationAttribute, GPUUUIDAttribute: b.GpuUuidAttribute,
		EntrypointImage: b.EntrypointImage, KernelServiceAccount: b.KernelServiceAccount,
		VolumePVCPrefix: b.VolumePvcPrefix, ClusterDomain: b.ClusterDomain, DisablePodGroups: b.DisablePodGroups,
		NetworkIsolation: b.NetworkIsolation, GatewayNamespace: b.GatewayNamespace,
	}
	var err error
	u.GPUDeviceAttributes, err = mapPatch("gpu_device_attributes", b.GpuDeviceAttributes)
	return u, err
}

func mapPatch[T any](field string, v patch.Value[T]) (patch.Value[map[string]string], error) {
	value, ok := v.Get()
	switch {
	case ok:
		m, err := stringMap(errcode.Update, field, value)
		if err != nil {
			return patch.Omit[map[string]string](), err
		}
		if m == nil {
			m = map[string]string{}
		}
		return patch.Set(m), nil
	case v.IsNull():
		return patch.Null[map[string]string](), nil
	default:
		return patch.Omit[map[string]string](), nil
	}
}

// stringMap reads an object of strings from the value the body holds.
func stringMap[T any](op errcode.Operation, field string, v T) (map[string]string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, executionenvironment.StringMapInvalid(op, field)
	}
	return executionenvironment.ParseStringMap(op, field, raw)
}

// jsonMap is a map as the JSON value of a response, nil for none.
func jsonMap(m map[string]string) *gen.JSON {
	if m == nil {
		return nil
	}
	v := gen.JSON(m)
	return &v
}

func response(v executionenvironment.ExecutionEnvironment) gen.ExecutionEnvironment {
	out := gen.ExecutionEnvironment{
		Id:           v.ID.UUID(),
		Name:         v.Name,
		Kind:         string(v.Kind),
		ApiAddress:   v.APIAddress,
		CaBundle:     v.CABundle,
		Namespace:    v.Namespace,
		NodeLabelKey: v.NodeLabelKey,
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,

		GpuDriver: v.GPUDriver, GpuDeviceClass: v.GPUDeviceClass, GpuMemoryCapacity: v.GPUMemoryCapacity,
		GpuModelAttribute: v.GPUModelAttribute, GpuGenerationAttribute: v.GPUGenerationAttribute, GpuUuidAttribute: v.GPUUUIDAttribute,
		GpuDeviceAttributes: jsonMap(v.GPUDeviceAttributes),
		EntrypointImage:     v.EntrypointImage, KernelServiceAccount: v.KernelServiceAccount,
		VolumePvcPrefix: v.VolumePVCPrefix, ClusterDomain: v.ClusterDomain, DisablePodGroups: v.DisablePodGroups,
		NetworkIsolation: v.NetworkIsolation, GatewayNamespace: v.GatewayNamespace,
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
