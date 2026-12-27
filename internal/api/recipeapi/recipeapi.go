// Package recipeapi holds the operations of the recipe the API calls and the form an answer
// gives its settings.
package recipeapi

import (
	"context"
	"encoding/json/jsontext"
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/capability"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// Ops are the operations of the recipe the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[recipe.CreateInput, recipe.Recipe]
	capability.Getter[recipeentity.RecipeID, recipe.Recipe]
	RevisionReader
	// BulkGetRevisionsByConfiguration and BulkGetRevisionsByDeviceSupport are
	// BulkGetRevisions of the revision of a run configuration and of a device support.
	BulkGetRevisionsByConfiguration(ctx context.Context, ids []recipeentity.ConfigurationID) (query.Partial[recipeentity.ConfigurationID, recipe.RevisionOf], error)
	BulkGetRevisionsByDeviceSupport(ctx context.Context, ids []recipeentity.DeviceSupportID) (query.Partial[recipeentity.DeviceSupportID, recipe.RevisionOf], error)
}

// RevisionReader reads revisions of recipes, current or not, each with its recipe, with the
// READ of the recipe: what a workload that started from a recipe shows.
type RevisionReader interface {
	BulkGetRevisions(ctx context.Context, ids []recipeentity.RevisionID) (query.Partial[recipeentity.RevisionID, recipe.RevisionOf], error)
}

// Ref is the ids a response shows of the recipe a workload started from. All are nil for a
// workload with no recipe and for a recipe the acting user cannot read.
type Ref struct {
	RecipeID, RevisionID, ConfigurationID *uuid.UUID
}

// Refs are the recipes of the revisions that were read.
type Refs map[recipeentity.RevisionID]recipeentity.RecipeID

// ReadRefs reads the recipes of the workloads in one read, and none when no workload started
// from a recipe.
func ReadRefs(ctx context.Context, r RevisionReader, sources []recipeentity.Source) (Refs, error) {
	var ids []recipeentity.RevisionID
	for _, s := range sources {
		if s.RevisionID != nil && !slices.Contains(ids, *s.RevisionID) {
			ids = append(ids, *s.RevisionID)
		}
	}
	if len(ids) == 0 {
		return Refs{}, nil
	}
	res, err := r.BulkGetRevisions(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(Refs, len(res.Successes))
	for _, v := range res.Successes {
		out[v.Revision.ID] = v.Recipe.ID
	}
	return out, nil
}

// Of is the Ref of one workload of those read.
func (r Refs) Of(s recipeentity.Source) Ref {
	if s.RevisionID == nil {
		return Ref{}
	}
	id, ok := r[*s.RevisionID]
	if !ok {
		return Ref{}
	}
	out := Ref{RecipeID: new(id.UUID()), RevisionID: new(s.RevisionID.UUID())}
	if s.ConfigurationID != nil {
		out.ConfigurationID = new(s.ConfigurationID.UUID())
	}
	return out
}

// ChangedFields is the list of the changed settings, empty and not null for none.
func ChangedFields(s recipeentity.Source) []string {
	return append([]string{}, s.ChangedFields...)
}

// Settings writes stored settings as an answer gives them: without the images they refer to,
// whose READ the READ of a recipe does not give.
func Settings(s recipe.Settings) (jsontext.Value, error) {
	bare, references := recipe.Split(s)
	shown, err := recipe.Join(bare, slices.DeleteFunc(references, func(r recipe.PlacedReference) bool {
		return r.Kind == recipe.ReferenceImage
	}))
	if err != nil {
		return nil, err
	}
	return recipe.Marshal(shown)
}
