package artifactregistriesrest

import (
	"encoding/json"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifactregistries/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminArtifactRegistryFilter) (artifactregistry.Filter, error) {
	var out artifactregistry.Filter
	var err error
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.URL = restfilter.String((*restfilter.StringInput)(f.Url))
	out.Type = restfilter.String((*restfilter.StringInput)(f.Type))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.CredentialID = restfilter.UUID((*restfilter.UUIDInput)(f.CredentialId))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.Labels = labelRelation(f.Labels)
	if f.Settings != nil {
		raw, err := json.Marshal(*f.Settings)
		if err != nil {
			return out, artifactapi.RegistryInvalidFilter("settings is not valid JSON")
		}
		if out.Settings, err = artifactapi.SettingsConds(raw, artifactapi.RegistryInvalidFilter); err != nil {
			return out, err
		}
	}
	if r := f.Artifacts; r != nil {
		if out.Artifacts, err = relation(relationIn[gen.ArtifactFilter](*r), artifactFilter); err != nil {
			return out, err
		}
	}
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

// readableFilter converts the filter of the search of the readable registries.
func readableFilter(f gen.ArtifactRegistryFilter) (artifactregistry.Filter, error) {
	var out artifactregistry.Filter
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.URL = restfilter.String((*restfilter.StringInput)(f.Url))
	out.Type = restfilter.String((*restfilter.StringInput)(f.Type))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.CredentialID = restfilter.UUID((*restfilter.UUIDInput)(f.CredentialId))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	if f.Settings != nil {
		raw, err := json.Marshal(*f.Settings)
		if err != nil {
			return out, artifactapi.RegistryInvalidFilter("settings is not valid JSON")
		}
		if out.Settings, err = artifactapi.SettingsConds(raw, artifactapi.RegistryInvalidFilter); err != nil {
			return out, err
		}
	}
	return out, nil
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminArtifactRegistryFilter) ([]artifactregistry.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]artifactregistry.Filter, len(*list))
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

// relationIn is the modes of a generated relation filter, in the field order of the generated
// types, so that a conversion from one compiles while the generated type keeps these fields.
type relationIn[I any] struct {
	Every  *I
	Exists *bool
	None   *I
	Some   *I
}

// relation converts a relation filter: conv converts the filter of one mode.
func relation[I, O any](r relationIn[I], conv func(I) (O, error)) (*query.Relation[O], error) {
	out := &query.Relation[O]{Exists: r.Exists}
	for _, e := range []struct {
		in  *I
		out **O
	}{{r.Some, &out.Some}, {r.Every, &out.Every}, {r.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := conv(*e.in)
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}

// artifactFilter converts the filter on an artifact of a registry.
func artifactFilter(f gen.ArtifactFilter) (artifactregistry.ArtifactFilter, error) {
	out := artifactregistry.ArtifactFilter{
		EntityID:           restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:               restfilter.String((*restfilter.StringInput)(f.Name)),
		RegistryID:         restfilter.UUID((*restfilter.UUIDInput)(f.RegistryId)),
		SourceRegistryType: restfilter.String((*restfilter.StringInput)(f.SourceRegistryType)),
		Readonly:           f.Readonly,
		ScannedAt:          restfilter.DateTime((*restfilter.DateTimeInput)(f.ScannedAt)),
		CreatedAt:          restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:          restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	if out.Type, err = restfilter.EnumFilter[gen.ArtifactType, string](artifactapi.RegistryInvalidFilter, (*restfilter.EnumInput[gen.ArtifactType])(f.Type)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.ArtifactState, lifecycle.State](artifactapi.RegistryInvalidFilter, (*restfilter.EnumInput[gen.ArtifactState])(f.State)); err != nil {
		return out, err
	}
	return out, nil
}
