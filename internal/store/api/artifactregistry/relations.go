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

// artifactReady limits the artifacts of a filter that names no state to the ready ones.
func artifactReady(f artifactregistry.ArtifactFilter) search.Cond {
	if f.State != nil {
		return search.Cond{}
	}
	return search.Eq(schema.ArtifactsState, string(lifecycle.StateReady))
}

// artifactRelationCond turns the condition of a registry search on its artifacts into a
// condition on the registry: some is an Exists, none its negation, every the negation of an
// Exists of the artifacts that do not match, so a registry with no artifact satisfies it, and
// exists tells whether there is a ready artifact at all. Each mode counts the ready artifacts
// unless its filter names a state.
func artifactRelationCond(r query.Relation[artifactregistry.ArtifactFilter]) search.Cond {
	join := schema.ArtifactsRegistryID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, search.And(artifactChildCond(*r.Some), artifactReady(*r.Some))))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, search.And(artifactChildCond(*r.None), artifactReady(*r.None)))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.And(search.Not(artifactChildCond(*r.Every)), artifactReady(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.Eq(schema.ArtifactsState, string(lifecycle.StateReady)))
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// artifactChildCond is the condition of a matching mode on the artifacts. A mode with no
// condition is invalid.
func artifactChildCond(f artifactregistry.ArtifactFilter) search.Cond {
	c := artifactCond(f)
	if f == (artifactregistry.ArtifactFilter{}) {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	return c
}

// artifactCond is the condition of a filter on an artifact of a registry.
func artifactCond(f artifactregistry.ArtifactFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ArtifactsID, *f.EntityID, false, entity.NewID[entity.ArtifactKind]))
	}
	if f.Type != nil {
		cs = append(cs, enumCond(schema.ArtifactsType, f.Type))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ArtifactsName, *f.Name))
	}
	if f.RegistryID != nil {
		cs = append(cs, uuidCond(schema.ArtifactsRegistryID, *f.RegistryID, false, entity.NewID[entity.ArtifactRegistryKind]))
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
