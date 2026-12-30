package projectsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// imageFilter converts the filter of the images of a project: the fields of the image.
func imageFilter(f gen.ImageFilter) (image.Filter, error) {
	str := func(s *gen.StringFilter) *query.StringFilter { return restfilter.String((*restfilter.StringInput)(s)) }
	out := image.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), NamespaceID: restfilter.UUID((*restfilter.UUIDInput)(f.NamespaceId)),
		CreatorID: restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId)), IsLocal: f.IsLocal, Customized: f.Customized,
		LastUsedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.LastUsedAt)), CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Name:      str(f.Name), RegistryHost: str(f.RegistryHost), Project: str(f.Project), Image: str(f.Image),
		Tag: str(f.Tag), Architecture: str(f.Architecture), ConfigDigest: str(f.ConfigDigest), Accelerators: str(f.Accelerators),
	}
	var err error
	if out.Type, err = restfilter.EnumFilter[gen.ImageType, image.Type](imageapi.InvalidFilter, (*restfilter.EnumInput[gen.ImageType])(f.Type)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.ImageState, lifecycle.State](imageapi.InvalidFilter, (*restfilter.EnumInput[gen.ImageState])(f.State)); err != nil {
		return out, err
	}
	out.DesiredState, err = restfilter.EnumFilter[gen.ImageDesiredState, lifecycle.DesiredState](imageapi.InvalidFilter, (*restfilter.EnumInput[gen.ImageDesiredState])(f.DesiredState))
	return out, err
}

// imageOrders converts the order keys of the images of a project.
func imageOrders(keys *[]gen.ImageOrderBy) ([]query.Order[image.OrderField], error) {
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

// SearchImagesOfProject reads one page of the images a project may use.
func (h *Handler) SearchImagesOfProject(ctx context.Context, req gen.SearchImagesOfProjectRequestObject) (gen.SearchImagesOfProjectResponseObject, error) {
	var in image.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = imageFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.Order, err = imageOrders(b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.images.SearchOfProject(ctx, projectID(req.ProjectId), in)
	if err != nil {
		return nil, err
	}
	out := gen.ImagePage{Items: make([]gen.Image, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, imageResponse(v))
	}
	return gen.SearchImagesOfProject200JSONResponse(out), nil
}

func imageResponse(img image.Image) gen.Image {
	out := gen.Image{
		Id: img.ID.UUID(), Name: img.Name, RegistryHost: img.RegistryHost, Project: img.Project, Image: img.Image, Tag: img.Tag,
		Architecture: img.Architecture, ConfigDigest: img.ConfigDigest, SizeBytes: img.SizeBytes, IsLocal: img.IsLocal,
		Type: gen.ImageType(img.Type), Accelerators: img.Accelerators, Customized: img.Customized, NamespaceId: img.NamespaceID.UUID(),
		State: gen.ImageState(img.State), LastUsedAt: img.LastUsedAt, CreatedAt: img.CreatedAt, UpdatedAt: img.UpdatedAt,
		Labels:         make([]gen.ImageLabel, len(img.Labels)),
		LabelOverrides: make([]gen.ImageLabelOverride, len(img.LabelOverrides)),
		ResourceLimits: make([]gen.ImageResourceLimit, len(img.ResourceLimits)),
	}
	if img.Entrypoint != nil {
		out.Entrypoint = &img.Entrypoint
	}
	if img.Cmd != nil {
		out.Cmd = &img.Cmd
	}
	if out.Accelerators == nil {
		out.Accelerators = []string{}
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
