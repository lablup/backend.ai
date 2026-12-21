package imagesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/images/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops    imageapi.Ops
	scans  imageapi.ScanOps
	agents imageapi.InstalledAgentsOps
}

// Ops are the operations the routes of the tag call: the image, the scan of its namespace and
// the agents it is installed on.
type Ops struct {
	Images imageapi.Ops
	Scans  imageapi.ScanOps
	Agents imageapi.InstalledAgentsOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops.Images, scans: ops.Scans, agents: ops.Agents}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// GetImage reads one image.
func (h *Handler) GetImage(ctx context.Context, req gen.GetImageRequestObject) (gen.GetImageResponseObject, error) {
	img, err := h.ops.Get(ctx, imageID(req.ImageId))
	if err != nil {
		return nil, err
	}
	return gen.GetImage200JSONResponse(response(img)), nil
}

// AdminSearchImages reads one page of images.
func (h *Handler) AdminSearchImages(ctx context.Context, req gen.AdminSearchImagesRequestObject) (gen.AdminSearchImagesResponseObject, error) {
	var in image.SearchInput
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
		if in.Order, err = orders(b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchImages200JSONResponse(page(res)), nil
}

// ScopedSearchImages reads one page of the images of the container registry namespaces of
// the scope.
func (h *Handler) ScopedSearchImages(ctx context.Context, req gen.ScopedSearchImagesRequestObject) (gen.ScopedSearchImagesResponseObject, error) {
	b := req.Body
	var in image.SearchInput
	pg, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in.Page = pg
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if in.Order, err = orders(b.OrderBy); err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, namespaceIDs(b.Scope.ContainerRegistryNamespaceIds), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchImages200JSONResponse(page(res)), nil
}

// ProjectSearchImages reads one page of the images a project may use.
func (h *Handler) ProjectSearchImages(ctx context.Context, req gen.ProjectSearchImagesRequestObject) (gen.ProjectSearchImagesResponseObject, error) {
	b := req.Body
	var in image.SearchInput
	pg, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in.Page = pg
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if in.Order, err = orders(b.OrderBy); err != nil {
		return nil, err
	}
	res, err := h.ops.ProjectSearch(ctx, entity.NewID[entity.ProjectKind](b.ProjectId), in)
	if err != nil {
		return nil, err
	}
	return gen.ProjectSearchImages200JSONResponse(page(res)), nil
}

// PublicSearchImages reads one page of the images of the public container registry
// namespaces.
func (h *Handler) PublicSearchImages(ctx context.Context, req gen.PublicSearchImagesRequestObject) (gen.PublicSearchImagesResponseObject, error) {
	var in image.SearchInput
	if b := req.Body; b != nil {
		pg, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = pg
		if b.Filter != nil {
			if in.Filter, err = publicFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.Order, err = orders(b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchImages200JSONResponse(page(res)), nil
}

// UpdateImage changes the fields sent.
func (h *Handler) UpdateImage(ctx context.Context, req gen.UpdateImageRequestObject) (gen.UpdateImageResponseObject, error) {
	img, err := h.ops.Update(ctx, imageID(req.ImageId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateImage200JSONResponse(response(img)), nil
}

// DeleteImage soft deletes an image.
func (h *Handler) DeleteImage(ctx context.Context, req gen.DeleteImageRequestObject) (gen.DeleteImageResponseObject, error) {
	img, err := h.ops.SoftDelete(ctx, imageID(req.ImageId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteImage200JSONResponse(response(img)), nil
}

// RestoreImage restores a soft deleted image.
func (h *Handler) RestoreImage(ctx context.Context, req gen.RestoreImageRequestObject) (gen.RestoreImageResponseObject, error) {
	img, err := h.ops.Restore(ctx, imageID(req.ImageId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreImage200JSONResponse(response(img)), nil
}

// PurgeImage requests the permanent deletion of a soft deleted image.
func (h *Handler) PurgeImage(ctx context.Context, req gen.PurgeImageRequestObject) (gen.PurgeImageResponseObject, error) {
	img, err := h.ops.Purge(ctx, imageID(req.ImageId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeImage202JSONResponse(response(img)), nil
}

// PartialBulkUpdateImage updates each image of the items.
func (h *Handler) PartialBulkUpdateImage(ctx context.Context, req gen.PartialBulkUpdateImageRequestObject) (gen.PartialBulkUpdateImageResponseObject, error) {
	items := make([]image.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = image.UpdateItem{ID: imageID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateImage200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteImage soft deletes each image of the ids.
func (h *Handler) PartialBulkDeleteImage(ctx context.Context, req gen.PartialBulkDeleteImageRequestObject) (gen.PartialBulkDeleteImageResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, imageIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteImage200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreImage restores each image of the ids.
func (h *Handler) PartialBulkRestoreImage(ctx context.Context, req gen.PartialBulkRestoreImageRequestObject) (gen.PartialBulkRestoreImageResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, imageIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreImage200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeImage requests the permanent deletion of each image of the ids.
func (h *Handler) PartialBulkPurgeImage(ctx context.Context, req gen.PartialBulkPurgeImageRequestObject) (gen.PartialBulkPurgeImageResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, imageIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeImage202JSONResponse(payload(res)), nil
}

// AddImageAlias adds an alias to an image.
func (h *Handler) AddImageAlias(ctx context.Context, req gen.AddImageAliasRequestObject) (gen.AddImageAliasResponseObject, error) {
	a, err := h.ops.AddAlias(ctx, image.AddAliasInput{ImageID: imageID(req.Body.ImageId), Alias: req.Body.Alias})
	if err != nil {
		return nil, err
	}
	return gen.AddImageAlias201JSONResponse(aliasResponse(a)), nil
}

// RemoveImageAlias removes an alias from its image.
func (h *Handler) RemoveImageAlias(ctx context.Context, req gen.RemoveImageAliasRequestObject) (gen.RemoveImageAliasResponseObject, error) {
	a, err := h.ops.RemoveAlias(ctx, entity.NewFieldID[entity.ImageAliasKind](req.ImageAliasId))
	if err != nil {
		return nil, err
	}
	return gen.RemoveImageAlias200JSONResponse(gen.RemovedImageAlias{Id: a.ID.UUID(), ImageId: a.ImageID.UUID(), Alias: a.Alias}), nil
}

// PurgeAgentImages records the request to delete images from the disk of an agent and answers
// with the agent. The worker sends the request to the runtime of the agent.
func (h *Handler) PurgeAgentImages(ctx context.Context, req gen.PurgeAgentImagesRequestObject) (gen.PurgeAgentImagesResponseObject, error) {
	if h.agents == nil {
		return nil, errcode.NewEntity(image.EntityType(), errcode.Update, errcode.Internal).WithMsg("the agent operations are not set")
	}
	in := agent.PurgeImagesInput{
		ID: entity.NewID[entity.AgentKind](req.AgentId), ImageIDs: imageIDs(req.Body.ImageIds),
		Force: req.Body.Force != nil && *req.Body.Force, NoPrune: req.Body.NoPrune != nil && *req.Body.NoPrune,
	}
	a, err := h.agents.PurgeImages(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PurgeAgentImages202JSONResponse(agentResponse(a)), nil
}

// SearchImageInstalledAgents reads one page of the agents the image is installed on.
func (h *Handler) SearchImageInstalledAgents(ctx context.Context, req gen.SearchImageInstalledAgentsRequestObject) (gen.SearchImageInstalledAgentsResponseObject, error) {
	var args pageinput.Args
	if b := req.Body; b != nil {
		args = pageinput.Args{Limit: b.Limit, Offset: b.Offset}
	}
	page, err := args.Page()
	if err != nil {
		return nil, err
	}
	if h.agents == nil {
		return nil, errcode.NewEntity(image.EntityType(), errcode.Search, errcode.Internal).WithMsg("the agent operations are not set")
	}
	id := imageID(req.ImageId)
	if _, err := h.ops.Get(ctx, id); err != nil {
		return nil, err
	}
	res, err := imageapi.InstalledAgents(ctx, h.agents, id, page)
	if err != nil {
		return nil, err
	}
	return gen.SearchImageInstalledAgents200JSONResponse(agentPage(res)), nil
}

// ScanImage asks for the scan of the image and its tag in its namespace.
func (h *Handler) ScanImage(ctx context.Context, req gen.ScanImageRequestObject) (gen.ScanImageResponseObject, error) {
	if h.scans == nil {
		return nil, errcode.NewEntity(image.EntityType(), errcode.Update, errcode.Internal).WithMsg("the namespace scan operations are not set")
	}
	v, err := imageapi.RequestScan(ctx, h.ops, h.scans, imageID(req.ImageId))
	if err != nil {
		return nil, err
	}
	return gen.ScanImage202JSONResponse(scanResponse(v)), nil
}

func scanResponse(v registrynamespace.Scan) gen.ContainerRegistryNamespaceScan {
	out := gen.ContainerRegistryNamespaceScan{
		Id: v.ID.UUID(), NamespaceId: v.NamespaceID.UUID(), Reference: v.Reference,
		ScannedCount: v.ScannedCount, SkippedCount: v.SkippedCount, FailedCount: v.FailedCount,
		State: gen.ContainerRegistryNamespaceScanState(v.State), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.DesiredState != registrynamespace.ScanNoRequest {
		d := gen.ContainerRegistryNamespaceScanDesiredState(v.DesiredState)
		out.DesiredState = &d
	}
	return out
}

func agentPage(res query.Result[agent.Agent]) gen.AgentPage {
	out := gen.AgentPage{Items: make([]gen.Agent, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, agentResponse(v))
	}
	return out
}

func agentResponse(v agent.Agent) gen.Agent {
	a := gen.Agent{
		Id: v.ID.UUID(), Name: v.Name, ResourceGroupId: v.ResourceGroupID.UUID(), Schedulable: v.Schedulable,
		Status: gen.AgentStatus(v.Status), FirstContactAt: v.FirstContactAt, Region: v.Region, Addr: v.Addr, PublicHost: v.PublicHost,
		Architecture: v.Architecture, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ComputePlugins: make([]gen.AgentComputePlugin, len(v.ComputePlugins)),
		Resources:      make([]gen.AgentResource, len(v.Resources)),
	}
	for i, p := range v.ComputePlugins {
		a.ComputePlugins[i] = gen.AgentComputePlugin{PluginName: p.Name, Value: p.Value}
	}
	for i, r := range v.Resources {
		a.Resources[i] = gen.AgentResource{
			Id: r.ID.UUID(), AgentId: r.AgentID.UUID(), SlotName: r.SlotName, Capacity: r.Capacity, Prereserved: r.Prereserved,
			Reserved: r.Reserved, Used: r.Used, Free: r.Free, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
	}
	return a
}

func imageID(id openapi_types.UUID) entity.ImageID { return entity.NewID[entity.ImageKind](id) }

func imageIDs(ids []openapi_types.UUID) []entity.ImageID {
	out := make([]entity.ImageID, len(ids))
	for i, id := range ids {
		out[i] = imageID(id)
	}
	return out
}

func namespaceIDs(ids []openapi_types.UUID) []entity.ContainerRegistryNamespaceID {
	out := make([]entity.ContainerRegistryNamespaceID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewID[entity.ContainerRegistryNamespaceKind](id)
	}
	return out
}

// updateInput converts an update body. A field left out is omitted.
func updateInput(b gen.UpdateImageInput) image.UpdateInput {
	var in image.UpdateInput
	if b.Type != nil {
		in.Type = patch.Set(image.Type(*b.Type))
	}
	if b.LabelOverrides != nil {
		list := make([]image.LabelOverride, len(*b.LabelOverrides))
		for i, o := range *b.LabelOverrides {
			list[i] = image.LabelOverride{Key: o.Key, Value: o.Value}
		}
		in.LabelOverrides = patch.Set(list)
	}
	if b.ResourceLimits != nil {
		list := make([]image.ResourceLimit, len(*b.ResourceLimits))
		for i, l := range *b.ResourceLimits {
			list[i] = image.ResourceLimit{SlotName: l.SlotName, Min: l.Min, Max: l.Max}
		}
		in.ResourceLimits = patch.Set(list)
	}
	return in
}

func response(img image.Image) gen.Image {
	out := gen.Image{
		Id:             img.ID.UUID(),
		Name:           img.Name,
		RegistryHost:   img.RegistryHost,
		Project:        img.Project,
		Image:          img.Image,
		Tag:            img.Tag,
		Architecture:   img.Architecture,
		ConfigDigest:   img.ConfigDigest,
		SizeBytes:      img.SizeBytes,
		IsLocal:        img.IsLocal,
		Type:           gen.ImageType(img.Type),
		Accelerators:   nonNil(img.Accelerators),
		Labels:         make([]gen.ImageLabel, len(img.Labels)),
		LabelOverrides: make([]gen.ImageLabelOverride, len(img.LabelOverrides)),
		ResourceLimits: make([]gen.ImageResourceLimit, len(img.ResourceLimits)),
		Customized:     img.Customized,
		NamespaceId:    img.NamespaceID.UUID(),
		State:          gen.ImageState(img.State),
		LastUsedAt:     img.LastUsedAt,
		CreatedAt:      img.CreatedAt,
		UpdatedAt:      img.UpdatedAt,
	}
	for i, l := range img.Labels {
		out.Labels[i] = gen.ImageLabel{Key: l.Key, Value: l.Value}
	}
	for i, o := range img.LabelOverrides {
		out.LabelOverrides[i] = gen.ImageLabelOverride{Key: o.Key, Value: o.Value}
	}
	for i, l := range img.ResourceLimits {
		out.ResourceLimits[i] = gen.ImageResourceLimit{SlotName: l.SlotName, Min: l.Min, Max: l.Max}
	}
	if img.CreatorID != nil {
		id := img.CreatorID.UUID()
		out.CreatorId = &id
	}
	if img.DesiredState != lifecycle.NoRequest {
		s := gen.ImageDesiredState(img.DesiredState)
		out.DesiredState = &s
	}
	return out
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func aliasResponse(a image.Alias) gen.ImageAlias {
	return gen.ImageAlias{Id: a.ID.UUID(), ImageId: a.ImageID.UUID(), Alias: a.Alias}
}

func page(res query.Result[image.Image]) gen.ImagePage {
	out := gen.ImagePage{Items: make([]gen.Image, 0, len(res.Items)), TotalCount: res.Total}
	for _, img := range res.Items {
		out.Items = append(out.Items, response(img))
	}
	return out
}

func payload(res query.Partial[entity.ImageID, image.Image]) gen.PartialBulkImagePayload {
	out := gen.PartialBulkImagePayload{
		Successes: make([]gen.Image, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, img := range res.Successes {
		out.Successes = append(out.Successes, response(img))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: imageapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key; a
// direction that is not asc or desc is invalid input.
func orders(keys *[]gen.ImageOrderBy) ([]query.Order[image.OrderField], error) {
	if keys == nil {
		return nil, nil
	}
	out := make([]query.Order[image.OrderField], 0, len(*keys))
	for _, k := range *keys {
		for _, e := range []struct {
			field image.OrderField
			dir   *gen.OrderDirection
		}{
			{image.OrderCreatedAt, k.CreatedAt}, {image.OrderUpdatedAt, k.UpdatedAt}, {image.OrderName, k.Name},
			{image.OrderImage, k.Image}, {image.OrderRegistryHost, k.RegistryHost},
			{image.OrderArchitecture, k.Architecture}, {image.OrderLastUsedAt, k.LastUsedAt},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(imageapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[image.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
