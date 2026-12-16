package artifactsrest

import (
	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifacts/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search. The registry and revisions conditions are
// not supported and are rejected rather than ignored.
func globalFilter(f gen.AdminArtifactFilter) (artifact.Filter, error) {
	if f.Registry != nil || f.Revisions != nil {
		return artifact.Filter{}, artifactapi.ArtifactInvalidFilter(artifactapi.UnsupportedRelation)
	}
	var out artifact.Filter
	var err error
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.RegistryID = restfilter.UUID((*restfilter.UUIDInput)(f.RegistryId))
	out.SourceRegistryType = restfilter.String((*restfilter.StringInput)(f.SourceRegistryType))
	out.Readonly = f.Readonly
	if out.Type, err = restfilter.EnumFilter[gen.ArtifactType, string](artifactapi.ArtifactInvalidFilter, (*restfilter.EnumInput[gen.ArtifactType])(f.Type)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.ArtifactState, lifecycle.State](artifactapi.ArtifactInvalidFilter, (*restfilter.EnumInput[gen.ArtifactState])(f.State)); err != nil {
		return out, err
	}
	out.ScannedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.ScannedAt))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.Labels = labelRelation(f.Labels)
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminArtifactFilter) ([]artifact.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]artifact.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func labelRelation(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Every: labelInput(f.Every), Exists: f.Exists, None: labelInput(f.None), Some: labelInput(f.Some),
	})
}

func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
}
