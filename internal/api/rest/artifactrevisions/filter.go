package artifactrevisionsrest

import (
	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/rest/artifactrevisions/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
)

// globalFilter converts the filter of the search.
func globalFilter(f gen.AdminArtifactRevisionFilter) (artifactrevision.Filter, error) {
	var out artifactrevision.Filter
	var err error
	out.FieldID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.ArtifactID = restfilter.UUID((*restfilter.UUIDInput)(f.ArtifactId))
	out.Version = restfilter.String((*restfilter.StringInput)(f.Version))
	out.SizeBytes = restfilter.BigInt((*restfilter.BigIntInput)(f.SizeBytes))
	out.StorageNamespaceID = restfilter.UUID((*restfilter.UUIDInput)(f.StorageNamespaceId))
	out.TargetVFolderID = restfilter.UUID((*restfilter.UUIDInput)(f.TargetVfolderId))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.SourceUpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.SourceUpdatedAt))
	inv := artifactapi.RevisionInvalidFilter
	if out.DesiredState, err = restfilter.EnumFilter[gen.ArtifactRevisionDesiredState, artifactrevision.DesiredState](inv, (*restfilter.EnumInput[gen.ArtifactRevisionDesiredState])(f.DesiredState)); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.ArtifactRevisionState, artifactrevision.State](inv, (*restfilter.EnumInput[gen.ArtifactRevisionState])(f.State)); err != nil {
		return out, err
	}
	if out.RemoteState, err = restfilter.EnumFilter[gen.ArtifactRemoteState, artifactrevision.RemoteState](inv, (*restfilter.EnumInput[gen.ArtifactRemoteState])(f.RemoteState)); err != nil {
		return out, err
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
func nested(list *[]gen.AdminArtifactRevisionFilter) ([]artifactrevision.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]artifactrevision.Filter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
