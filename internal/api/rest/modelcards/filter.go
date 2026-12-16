package modelcardsrest

import (
	"github.com/lablup/backend.ai/internal/api/modelcardapi"
	"github.com/lablup/backend.ai/internal/api/rest/modelcards/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
)

// adminFilter converts the filter of the top-level search.
func adminFilter(f gen.AdminModelCardFilter) (modelcard.Filter, error) {
	out, err := baseFilter(gen.ModelCardFilter{
		AccessLevel: f.AccessLevel, Architecture: f.Architecture, Author: f.Author, Category: f.Category, CreatedAt: f.CreatedAt,
		CreatorId: f.CreatorId, Framework: f.Framework, Id: f.Id, Label: f.Label, License: f.License, ModelVersion: f.ModelVersion,
		Name: f.Name, ProjectId: f.ProjectId, Task: f.Task, Title: f.Title, UpdatedAt: f.UpdatedAt, VfolderId: f.VfolderId,
	})
	if err != nil {
		return modelcard.Filter{}, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND, adminFilter); err != nil {
		return modelcard.Filter{}, err
	}
	if out.Or, err = nested(f.OR, adminFilter); err != nil {
		return modelcard.Filter{}, err
	}
	if out.Not, err = nested(f.NOT, adminFilter); err != nil {
		return modelcard.Filter{}, err
	}
	return out, nil
}

// scopedFilter converts the filter of the scoped search.
func scopedFilter(f gen.ScopedModelCardFilter) (modelcard.Filter, error) {
	out, err := baseFilter(gen.ModelCardFilter{
		AccessLevel: f.AccessLevel, Architecture: f.Architecture, Author: f.Author, Category: f.Category, CreatedAt: f.CreatedAt,
		CreatorId: f.CreatorId, Framework: f.Framework, Id: f.Id, Label: f.Label, License: f.License, ModelVersion: f.ModelVersion,
		Name: f.Name, ProjectId: f.ProjectId, Task: f.Task, Title: f.Title, UpdatedAt: f.UpdatedAt, VfolderId: f.VfolderId,
	})
	if err != nil {
		return modelcard.Filter{}, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return modelcard.Filter{}, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return modelcard.Filter{}, err
	}
	if out.Not, err = nested(f.NOT, scopedFilter); err != nil {
		return modelcard.Filter{}, err
	}
	return out, nil
}

func nested[F any](list *[]F, convert func(F) (modelcard.Filter, error)) ([]modelcard.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]modelcard.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.ModelCardFilter) (modelcard.Filter, error) {
	var out modelcard.Filter
	var err error
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.ProjectID = restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId))
	out.VFolderID = restfilter.UUID((*restfilter.UUIDInput)(f.VfolderId))
	out.CreatorID = restfilter.UUID((*restfilter.UUIDInput)(f.CreatorId))
	out.Author = restfilter.String((*restfilter.StringInput)(f.Author))
	out.Title = restfilter.String((*restfilter.StringInput)(f.Title))
	out.ModelVersion = restfilter.String((*restfilter.StringInput)(f.ModelVersion))
	out.Task = restfilter.String((*restfilter.StringInput)(f.Task))
	out.Category = restfilter.String((*restfilter.StringInput)(f.Category))
	out.Architecture = restfilter.String((*restfilter.StringInput)(f.Architecture))
	out.Framework = restfilter.String((*restfilter.StringInput)(f.Framework))
	out.Label = restfilter.String((*restfilter.StringInput)(f.Label))
	out.License = restfilter.String((*restfilter.StringInput)(f.License))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	if f.AccessLevel != nil {
		out.AccessLevel, err = restfilter.EnumFilter[gen.ModelCardAccessLevel, modelcard.AccessLevel](modelcardapi.InvalidFilter, (*restfilter.EnumInput[gen.ModelCardAccessLevel])(f.AccessLevel))
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// presetFilter converts the filter of the available preset search.
func presetFilter(f gen.DeploymentRevisionPresetFilter) deploymentrevisionpreset.Filter {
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
	return out
}
