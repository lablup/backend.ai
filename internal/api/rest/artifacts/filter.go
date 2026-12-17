package artifactsrest

import (
	"encoding/json"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifacts/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminArtifactFilter) (artifact.Filter, error) {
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
	if f.Registry != nil {
		if out.Registry, err = relation(relationIn[gen.ArtifactRegistryFilter](*f.Registry), registryFilter); err != nil {
			return out, err
		}
	}
	if f.Revisions != nil {
		if out.Revisions, err = relation(relationIn[gen.ArtifactRevisionFilter](*f.Revisions), revisionFilter); err != nil {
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

// registryFilter converts the filter on the registry of an artifact.
func registryFilter(f gen.ArtifactRegistryFilter) (artifact.RegistryFilter, error) {
	out := artifact.RegistryFilter{
		EntityID:     restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:         restfilter.String((*restfilter.StringInput)(f.Name)),
		Type:         restfilter.String((*restfilter.StringInput)(f.Type)),
		URL:          restfilter.String((*restfilter.StringInput)(f.Url)),
		CredentialID: restfilter.UUID((*restfilter.UUIDInput)(f.CredentialId)),
		CreatedAt:    restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:    restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	if f.Settings != nil {
		raw, err := json.Marshal(*f.Settings)
		if err != nil {
			return out, artifactapi.ArtifactInvalidFilter("settings is not valid JSON")
		}
		if out.Settings, err = artifactapi.SettingsConds(raw, artifactapi.ArtifactInvalidFilter); err != nil {
			return out, err
		}
	}
	return out, nil
}

// revisionFilter converts the filter on a revision of an artifact.
func revisionFilter(f gen.ArtifactRevisionFilter) (artifact.RevisionFilter, error) {
	out := artifact.RevisionFilter{
		FieldID:            restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		ArtifactID:         restfilter.UUID((*restfilter.UUIDInput)(f.ArtifactId)),
		Version:            restfilter.String((*restfilter.StringInput)(f.Version)),
		SizeBytes:          restfilter.BigInt((*restfilter.BigIntInput)(f.SizeBytes)),
		StorageNamespaceID: restfilter.UUID((*restfilter.UUIDInput)(f.StorageNamespaceId)),
		TargetVFolderID:    restfilter.UUID((*restfilter.UUIDInput)(f.TargetVfolderId)),
		CreatedAt:          restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:          restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		SourceUpdatedAt:    restfilter.DateTime((*restfilter.DateTimeInput)(f.SourceUpdatedAt)),
	}
	var err error
	inv := artifactapi.ArtifactInvalidFilter
	if out.DesiredState, err = restfilter.EnumFilter[gen.ArtifactRevisionDesiredState, string](inv, (*restfilter.EnumInput[gen.ArtifactRevisionDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.ArtifactRevisionState, string](inv, (*restfilter.EnumInput[gen.ArtifactRevisionState])(f.State)); err != nil {
		return out, err
	}
	if out.RemoteState, err = restfilter.EnumFilter[gen.ArtifactRemoteState, string](inv, (*restfilter.EnumInput[gen.ArtifactRemoteState])(f.RemoteState)); err != nil {
		return out, err
	}
	return out, nil
}
