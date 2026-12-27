package kernelsrest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/kernelapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/kernels/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Handler implements the generated strict server interface of the tag. GetKernel reads the
// kernel under the READ of its session; AdminSearchKernels searches every kernel.
type Handler struct {
	ops     sessionapi.Ops
	kernels kernelapi.Ops
}

// Stores are the stores the handlers of the tag call.
type Stores struct {
	// Sessions reads one kernel under the READ of its session: the session Ops.
	Sessions sessionapi.Ops
	// Kernels searches the kernels: the kernel Ops.
	Kernels kernelapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. It is the line the routes of
// the manager app add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Sessions, kernels: stores.Kernels}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminSearchKernels searches every kernel under the global READ of the sessions. A search with
// no condition on the state returns the current kernels.
func (h *Handler) AdminSearchKernels(ctx context.Context, req gen.AdminSearchKernelsRequestObject) (gen.AdminSearchKernelsResponseObject, error) {
	var in kernel.SearchInput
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
	res, err := h.kernels.Search(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.KernelPage{Items: make([]gen.Kernel, 0, len(res.Items)), TotalCount: res.Total}
	for _, k := range res.Items {
		out.Items = append(out.Items, kernelResponse(k))
	}
	return gen.AdminSearchKernels200JSONResponse(out), nil
}

// GetKernel reads a kernel under the READ of its session.
func (h *Handler) GetKernel(ctx context.Context, req gen.GetKernelRequestObject) (gen.GetKernelResponseObject, error) {
	id := entity.NewFieldID[entity.KernelKind](req.KernelId)
	res, err := h.ops.BulkGetKernels(ctx, []entity.KernelID{id})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	return gen.GetKernel200JSONResponse(kernelResponse(res.Successes[0])), nil
}

// GetKernelDevices reads the GPUs a kernel got under the READ of its session.
func (h *Handler) GetKernelDevices(ctx context.Context, req gen.GetKernelDevicesRequestObject) (gen.GetKernelDevicesResponseObject, error) {
	id := entity.NewFieldID[entity.KernelKind](req.KernelId)
	res, err := h.ops.KernelDevicesOf(ctx, []entity.KernelID{id})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	var out gen.KernelDeviceList
	if list := res.Successes[0].Devices; list != nil {
		devices := make([]gen.KernelDevice, len(list))
		for i, d := range list {
			devices[i] = deviceResponse(d)
		}
		out.Devices = &devices
	}
	return gen.GetKernelDevices200JSONResponse(out), nil
}

func deviceResponse(v session.ReceivedDevice) gen.KernelDevice {
	out := gen.KernelDevice{Id: v.ID.UUID(), KernelId: v.KernelID.UUID(), Memory: v.Memory}
	if v.DeviceModelID != nil {
		id := v.DeviceModelID.UUID()
		out.DeviceModelId = &id
	}
	if n := v.Node; n != nil {
		id := n.AgentDeviceID
		out.AgentDeviceId, out.DeviceUuid, out.Driver, out.Pool, out.DeviceName = &id, n.DeviceUUID, &n.Driver, &n.Pool, &n.DeviceName
		attributes := gen.JSON(json.RawMessage(n.Attributes))
		out.Attributes = &attributes
	}
	return out
}

func kernelResponse(k session.Kernel) gen.Kernel {
	out := gen.Kernel{
		Id: k.ID.UUID(), SessionId: k.SessionID.UUID(), KernelGroupId: k.KernelGroupID.UUID(), ClusterRole: k.ClusterRole,
		ClusterIdx: int(k.ClusterIdx), LocalRank: int(k.LocalRank), ClusterHostname: k.ClusterHostname,
		State: gen.KernelState(k.State), StateChangedAt: k.StateChangedAt, Result: gen.SessionResult(k.Result),
		StartedAt: k.StartedAt, TerminatedAt: k.TerminatedAt, CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
	if k.AgentID != nil {
		id := k.AgentID.UUID()
		out.AgentId = &id
	}
	if k.ExitCode != nil {
		c := int(*k.ExitCode)
		out.ExitCode = &c
	}
	return out
}
