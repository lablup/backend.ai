package artifactregistrystore

import (
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// settingsColumn is the `settings` column as the search of the query keys names it.
const settingsColumn schema.Col[entityext.Settings] = "artifact_registries.settings"

// artifactRelation registers the to-many relation of the registry to its artifacts. Without a
// condition on the state in some, every or none, the related artifacts are the ready ones, as
// in the search of the artifacts.
func artifactRelation(r query.Relation[artifactregistry.ArtifactFilter]) search.Relation[artifactregistry.ArtifactFilter] {
	link := search.Link{Child: schema.ArtifactsRegistryID, Parent: schema.ArtifactRegistriesID}
	named := false
	for _, f := range []*artifactregistry.ArtifactFilter{r.Some, r.Every, r.None} {
		named = named || (f != nil && f.State != nil)
	}
	if !named {
		link.Where = search.Eq(schema.ArtifactsState, string(lifecycle.StateReady))
	}
	return search.NewRelation(artifactCond, link)
}

// artifactCond is the condition of a filter on an artifact of a registry.
func artifactCond(f artifactregistry.ArtifactFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ArtifactsID, *f.EntityID, entity.NewID[entity.ArtifactKind]))
	}
	if f.Type != nil {
		cs = append(cs, enumCond(schema.ArtifactsType, f.Type))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ArtifactsName, *f.Name))
	}
	if f.RegistryID != nil {
		cs = append(cs, uuidCond(schema.ArtifactsRegistryID, *f.RegistryID, entity.NewID[entity.ArtifactRegistryKind]))
	}
	if f.SourceRegistryType != nil {
		cs = append(cs, search.MatchNullable(schema.ArtifactsSourceRegistryType, *f.SourceRegistryType))
	}
	if f.Readonly != nil {
		cs = append(cs, search.Eq(schema.ArtifactsReadonly, *f.Readonly))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ArtifactsState, f.State))
	}
	if f.ScannedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactsScannedAt, *f.ScannedAt))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactsUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}
