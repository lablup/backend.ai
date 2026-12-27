// Package recipeapi holds the operations of the recipe the API calls and the form an answer
// gives its settings.
package recipeapi

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"

	"github.com/lablup/backend.ai/internal/domain/capability"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// Ops are the operations of the recipe the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[recipe.CreateInput, recipe.Recipe]
	capability.Getter[recipeentity.RecipeID, recipe.Recipe]
	Suggester
	capability.Updater[recipeentity.RecipeID, recipe.UpdateInput, recipe.UpdateItem, recipe.Recipe]
	capability.SoftDeleter[recipeentity.RecipeID, recipe.Recipe]
	capability.Purger[recipeentity.RecipeID, recipe.Recipe]
	RevisionReader
	// BulkGetRevisionsByConfiguration and BulkGetRevisionsByDeviceSupport are
	// BulkGetRevisions of the revision of a run configuration and of a device support.
	BulkGetRevisionsByConfiguration(ctx context.Context, ids []recipeentity.ConfigurationID) (query.Partial[recipeentity.ConfigurationID, recipe.RevisionOf], error)
	BulkGetRevisionsByDeviceSupport(ctx context.Context, ids []recipeentity.DeviceSupportID) (query.Partial[recipeentity.DeviceSupportID, recipe.RevisionOf], error)

	AddRevision(ctx context.Context, id recipeentity.RecipeID, in recipe.RevisionInput) (recipe.SavedRevision, error)
	ActivateRevision(ctx context.Context, id recipeentity.RecipeID, revision recipeentity.RevisionID) (recipe.Recipe, error)
	SearchRevisions(ctx context.Context, id recipeentity.RecipeID, in recipe.RevisionSearchInput) (query.Result[recipe.SavedRevision], error)
	capability.GlobalOffsetSearcher[recipe.SearchInput, recipe.Recipe]
	capability.ScopedOffsetSearcher[recipe.SearchScope, recipe.SearchInput, recipe.Recipe]
	// MySearch searches the recipes of the acting user.
	MySearch(ctx context.Context, in recipe.SearchInput) (query.Result[recipe.Recipe], error)
	// PublicSearch searches the public recipes.
	PublicSearch(ctx context.Context, in recipe.SearchInput) (query.Result[recipe.Recipe], error)
	VerifyDevice(ctx context.Context, in recipe.DeviceMarkInput) (recipe.DeviceSupport, error)
	UnverifyDevice(ctx context.Context, in recipe.DeviceMarkInput) (recipe.DeviceSupport, error)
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

// ImageReference is an image the settings refer to. ImageID is nil for a purged image.
type ImageReference struct {
	Path    string
	ImageID *uuid.UUID
}

// ImageReferences lists the images the settings refer to. An answer gives the id of one only
// to a caller that may read the image.
func ImageReferences(s recipe.Settings) []ImageReference {
	_, references := recipe.Split(s)
	out := []ImageReference{}
	for _, r := range references {
		if r.Kind != recipe.ReferenceImage {
			continue
		}
		v := ImageReference{Path: r.Path}
		if id, ok := r.Reference.ID(); ok {
			v.ImageID = &id
		}
		out = append(out, v)
	}
	return out
}

// DefaultFolder is the default folder of an input; false for an input with no default folder,
// which is also the form of a purged one.
func DefaultFolder(in recipe.Input) (uuid.UUID, bool) {
	if in.DefaultVFolderID == nil {
		return uuid.UUID{}, false
	}
	return in.DefaultVFolderID.ID()
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

// InputError is the error of an input of the write op that cannot be converted.
func InputError(op errcode.Operation, msg string) error {
	return errcode.NewEntity(recipe.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// SetScope sets the scope type of in, whose project and user ids are set. public is the
// public field of the input, the scope when neither id is set.
func SetScope(in *recipe.CreateInput, public *bool) error {
	switch {
	case in.ProjectID != nil:
		in.ScopeType = recipe.ScopeProject
	case in.UserID != nil:
		in.ScopeType = recipe.ScopeUser
	case public != nil && *public:
		in.ScopeType = recipe.ScopePublic
	default:
		return InputError(errcode.Create, "scope: public is true")
	}
	return nil
}

// CommonSettings reads the common settings of a new recipe.
func CommonSettings(kind recipe.Kind, raw []byte) (recipe.Settings, error) {
	return recipe.ParseAt(kind, "common: ", raw)
}

// ConfigurationSettings reads the settings of the configuration of name of a new recipe.
func ConfigurationSettings(kind recipe.Kind, name string, raw []byte) (recipe.Settings, error) {
	return recipe.ParseAt(kind, "configurations."+name+": ", raw)
}
