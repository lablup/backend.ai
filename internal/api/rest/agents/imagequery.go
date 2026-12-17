package agentsrest

import (
	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// imageFilter converts the filter of the installed images: the fields of the image.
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

// imageOrders converts the order keys of the installed images.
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
