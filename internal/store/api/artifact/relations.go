package artifactstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// settingsColumn is the `settings` column of a registry as the search of the query keys names
// it.
const settingsColumn schema.Col[entityext.Settings] = "artifact_registries.settings"

// registryRelation registers the to-one relation of the artifact to its registry.
func (s *Store) registryRelation() search.Relation[artifact.RegistryFilter] {
	return search.NewRelation(s.registryCond, search.Link{
		Child: schema.ArtifactRegistriesID, Parent: schema.ArtifactsRegistryID,
	})
}

// revisionRelation registers the to-many relation of the artifact to its revisions.
func revisionRelation() search.Relation[artifact.RevisionFilter] {
	return search.NewRelation(revisionCond, search.Link{
		Child: schema.ArtifactRevisionsArtifactID, Parent: schema.ArtifactsID,
	})
}

// registryCond is the condition of a filter on the registry of an artifact.
func (s *Store) registryCond(f artifact.RegistryFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRegistriesID, *f.EntityID, false, entity.NewID[entity.ArtifactRegistryKind]))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ArtifactRegistriesName, *f.Name))
	}
	if f.Type != nil {
		cs = append(cs, search.Match(schema.ArtifactRegistriesType, *f.Type))
	}
	if f.URL != nil {
		cs = append(cs, search.Match(schema.ArtifactRegistriesURL, *f.URL))
	}
	if len(f.Settings) > 0 {
		cs = append(cs, search.SettingsContains(
			search.SettingsColumns{Name: schema.ArtifactRegistriesType, Settings: settingsColumn},
			search.SettingsFilter{Keys: s.queryKeys, Name: typeNameOf(f.Type), Conds: f.Settings},
		))
	}
	if f.CredentialID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRegistriesCredentialID, *f.CredentialID, true, entity.NewID[entity.CredentialKind]))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRegistriesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRegistriesUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// typeNameOf is the entity extension name an equality condition on the type names, nil when
// the filter has none.
func typeNameOf(f *query.StringFilter) *entityext.Name {
	if f == nil || f.Equals == nil {
		return nil
	}
	n, err := entityext.ParseName(*f.Equals)
	if err != nil {
		return nil
	}
	return &n
}

// revisionCond is the condition of a filter on a revision of an artifact.
func revisionCond(f artifact.RevisionFilter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, plainUUIDCond(schema.ArtifactRevisionsID, *f.FieldID))
	}
	if f.ArtifactID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRevisionsArtifactID, *f.ArtifactID, false, entity.NewID[entity.ArtifactKind]))
	}
	if f.Version != nil {
		cs = append(cs, search.Match(schema.ArtifactRevisionsVersion, *f.Version))
	}
	if f.SizeBytes != nil {
		cs = append(cs, search.IntNullable(schema.ArtifactRevisionsSizeBytes, *f.SizeBytes))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ArtifactRevisionsDesiredState, f.DesiredState, true))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ArtifactRevisionsState, f.State, false))
	}
	if f.RemoteState != nil {
		cs = append(cs, enumCond(schema.ArtifactRevisionsRemoteState, f.RemoteState, true))
	}
	if f.StorageNamespaceID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRevisionsStorageNamespaceID, *f.StorageNamespaceID, true, entity.NewID[entity.StorageNamespaceKind]))
	}
	if f.TargetVFolderID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRevisionsTargetVfolderID, *f.TargetVFolderID, true, entity.NewID[entity.VFolderKind]))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRevisionsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRevisionsUpdatedAt, *f.UpdatedAt))
	}
	if f.SourceUpdatedAt != nil {
		cs = append(cs, search.TimeNullable(schema.ArtifactRevisionsSourceUpdatedAt, *f.SourceUpdatedAt))
	}
	return search.And(cs...)
}

// plainUUIDCond turns a UUID filter on a column of plain uuid.UUID into a condition.
func plainUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(plainUUIDs(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(plainUUIDs(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func plainUUIDs(col schema.Col[uuid.UUID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, id)
	}
	return out
}
