package deploymentrevisionpresetsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/deploymentrevisionpresets/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
)

func adminFilter(f gen.AdminDeploymentRevisionPresetFilter) (deploymentrevisionpreset.Filter, error) {
	out, err := baseFilter(gen.DeploymentRevisionPresetFilter{
		CreatedAt: f.CreatedAt, Description: f.Description, Id: f.Id, ImageId: f.ImageId, Name: f.Name, OpenToPublic: f.OpenToPublic,
		ReplicaCount: f.ReplicaCount, RuntimeVariantId: f.RuntimeVariantId, Strategy: f.Strategy, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return deploymentrevisionpreset.Filter{}, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND); err != nil {
		return deploymentrevisionpreset.Filter{}, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return deploymentrevisionpreset.Filter{}, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return deploymentrevisionpreset.Filter{}, err
	}
	return out, nil
}

func nested(list *[]gen.AdminDeploymentRevisionPresetFilter) ([]deploymentrevisionpreset.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]deploymentrevisionpreset.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.DeploymentRevisionPresetFilter) (deploymentrevisionpreset.Filter, error) {
	var out deploymentrevisionpreset.Filter
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.RuntimeVariantID = restfilter.UUID((*restfilter.UUIDInput)(f.RuntimeVariantId))
	out.ImageID = restfilter.UUID((*restfilter.UUIDInput)(f.ImageId))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.Description = restfilter.String((*restfilter.StringInput)(f.Description))
	out.Strategy = restfilter.String((*restfilter.StringInput)(f.Strategy))
	out.ReplicaCount = restfilter.Int((*restfilter.IntInput)(f.ReplicaCount))
	out.OpenToPublic = f.OpenToPublic
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}
