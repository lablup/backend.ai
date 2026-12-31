package recipestore

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// recipeRows is the recipes table as the standard operations see it: standard.Rows,
// standard.BulkRows, standard.Searchable, standard.Filler, standard.Lifetime (the soft delete
// and the restore), standard.Immediate (the purge, at once) and standard.Edit.
type recipeRows struct {
	s *Store
}

func (recipeRows) Type() entity.Type { return recipe.Type() }

func (recipeRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   recipe.GetOperation(),
		Update:                recipe.UpdateOperation(),
		SoftDelete:            recipe.SoftDeleteOperation(),
		Restore:               recipe.RestoreOperation(),
		Purge:                 recipe.PurgeOperation(),
		BulkGet:               recipe.BulkGetOperation(),
		PartialBulkUpdate:     recipe.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: recipe.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    recipe.PartialBulkRestoreOperation(),
		PartialBulkPurge:      recipe.PartialBulkPurgeOperation(),
	}
}

func (recipeRows) ValidateIDs(op errcode.Operation, ids []recipeentity.RecipeID) error {
	return recipe.ValidateBulkIDs(op, ids)
}

// Read reads the recipe with its current revision.
func (r recipeRows) Read(ctx context.Context, tx pgx.Tx, id recipeentity.RecipeID, op errcode.Operation) (recipe.Recipe, error) {
	got, err := r.ReadMany(ctx, tx, []recipeentity.RecipeID{id}, op)
	if err != nil {
		return recipe.Recipe{}, err
	}
	v, ok := got[id]
	if !ok {
		return recipe.Recipe{}, errcode.NewEntity(recipe.Type(), op, errcode.NotFound)
	}
	return v, nil
}

// ReadMany reads the recipes of ids with one statement for each table.
func (r recipeRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []recipeentity.RecipeID, op errcode.Operation) (map[recipeentity.RecipeID]recipe.Recipe, error) {
	out, err := r.s.read(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, recipe.Type(), op)
	}
	return out, nil
}

// children are the rows under the revisions, by revision.
type children struct {
	configurations map[recipeentity.RevisionID][]sqlgen.RecipeConfiguration
	supports       map[recipeentity.RevisionID][]sqlgen.RecipeDeviceSupport
	references     map[recipeentity.RevisionID][]sqlgen.ListReferencesRow
}

func (s *Store) read(ctx context.Context, conn sqlgen.DBTX, ids []recipeentity.RecipeID) (map[recipeentity.RecipeID]recipe.Recipe, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.GetRecipes(ctx, conn, raw)
	if err != nil {
		return nil, err
	}
	revisions := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		revisions = append(revisions, r.RevisionID.UUID())
	}
	kids, err := s.children(ctx, conn, revisions)
	if err != nil {
		return nil, err
	}
	out := make(map[recipeentity.RecipeID]recipe.Recipe, len(rows))
	for _, r := range rows {
		v, err := kids.recipe(r)
		if err != nil {
			return nil, fmt.Errorf("read the recipe %s: %w", r.ID, err)
		}
		out[r.ID] = v
	}
	return out, nil
}

func (s *Store) children(ctx context.Context, conn sqlgen.DBTX, revisions []uuid.UUID) (children, error) {
	out := children{
		configurations: map[recipeentity.RevisionID][]sqlgen.RecipeConfiguration{},
		supports:       map[recipeentity.RevisionID][]sqlgen.RecipeDeviceSupport{},
		references:     map[recipeentity.RevisionID][]sqlgen.ListReferencesRow{},
	}
	configurations, err := s.q.ListConfigurations(ctx, conn, revisions)
	if err != nil {
		return out, err
	}
	for _, c := range configurations {
		out.configurations[c.RevisionID] = append(out.configurations[c.RevisionID], c)
	}
	supports, err := s.q.ListDeviceSupports(ctx, conn, revisions)
	if err != nil {
		return out, err
	}
	for _, d := range supports {
		out.supports[d.RevisionID] = append(out.supports[d.RevisionID], d)
	}
	references, err := s.q.ListReferences(ctx, conn, revisions)
	if err != nil {
		return out, err
	}
	for _, r := range references {
		out.references[r.RevisionID] = append(out.references[r.RevisionID], r)
	}
	return out, nil
}

func (k children) recipe(r sqlgen.GetRecipesRow) (recipe.Recipe, error) {
	out := recipe.Recipe{
		ID: r.ID, Name: r.Name, Kind: recipe.Kind(r.Kind), ScopeType: recipe.ScopeType(r.ScopeType),
		ProjectID: r.ProjectID, UserID: r.UserID, CreatorID: r.CreatorID, State: lifecycle.State(r.State),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		Revision: recipe.SavedRevision{ID: r.RevisionID, Number: r.Number, CreatedAt: r.RevisionCreatedAt.Time},
	}
	if r.Description.Valid {
		out.Description = &r.Description.String
	}
	if r.DeletedAt.Valid {
		out.DeletedAt = &r.DeletedAt.Time
	}
	var err error
	out.Revision, err = k.revision(out.Kind, out.Revision, r.CommonSettings, r.Inputs)
	return out, err
}

// revision fills a revision from its stored settings and inputs and the rows under it.
func (k children) revision(kind recipe.Kind, out recipe.SavedRevision, rawCommon, rawInputs []byte) (recipe.SavedRevision, error) {
	common, inputs := k.placed(out.ID)
	var err error
	if out.Common, err = settings(kind, rawCommon, common[recipeentity.ConfigurationID{}]); err != nil {
		return out, err
	}
	var stored []recipe.Input
	if err := json.Unmarshal(rawInputs, &stored); err != nil {
		return out, fmt.Errorf("read recipe inputs: %w", err)
	}
	if out.Inputs, err = recipe.JoinInputs(stored, inputs); err != nil {
		return out, err
	}
	for _, d := range k.supports[out.ID] {
		out.Supports = append(out.Supports, support(d))
	}
	for _, c := range k.configurations[out.ID] {
		g := recipe.SavedConfiguration{ID: c.ID, Configuration: recipe.Configuration{
			Name: c.Name, Order: c.Rank,
			Condition: recipe.DeviceCondition{Type: recipe.ConditionType(c.DeviceCondition)},
		}}
		if c.MinDeviceMemory.Valid {
			g.Condition.MinMemory = &recipe.Size{Expr: strconv.FormatInt(c.MinDeviceMemory.Int64, 10)}
		}
		for _, d := range out.Supports {
			// A generic configuration has a support for each device marked, and names none.
			if g.Condition.Type == recipe.ConditionNamed && d.ConfigurationID != nil && *d.ConfigurationID == c.ID && d.DeviceModelID != nil {
				g.Condition.DeviceModelIDs = append(g.Condition.DeviceModelIDs, *d.DeviceModelID)
			}
		}
		if g.Settings, err = settings(kind, c.Settings, common[c.ID]); err != nil {
			return out, err
		}
		out.Configurations = append(out.Configurations, g)
	}
	return out, nil
}

// placed splits the references of a revision into those of the settings, keyed by
// configuration (uuid.Nil for the common settings), and those of the inputs. A virtual folder
// that was deleted leaves no default; any other deleted entity is a DeletedReference.
func (k children) placed(revision recipeentity.RevisionID) (map[recipeentity.ConfigurationID][]recipe.PlacedReference, []recipe.PlacedReference) {
	settings := map[recipeentity.ConfigurationID][]recipe.PlacedReference{}
	var inputs []recipe.PlacedReference
	for _, r := range k.references[revision] {
		p := recipe.PlacedReference{Kind: recipe.ReferenceKind(r.Kind), Path: r.Location, Reference: recipe.DeletedReference()}
		if id := target(r); id != uuid.Nil {
			p.Reference = recipe.NewReference(id)
		} else if p.Kind == recipe.ReferenceVFolder {
			continue
		}
		if r.ConfigurationID == nil && strings.HasPrefix(r.Location, "inputs.") {
			inputs = append(inputs, p)
			continue
		}
		var configuration recipeentity.ConfigurationID
		if r.ConfigurationID != nil {
			configuration = *r.ConfigurationID
		}
		settings[configuration] = append(settings[configuration], p)
	}
	return settings, inputs
}

// target is the id the row holds, uuid.Nil when the entity was deleted.
func target(r sqlgen.ListReferencesRow) uuid.UUID {
	switch {
	case r.ImageID != nil:
		return r.ImageID.UUID()
	case r.RuntimeVariantID != nil:
		return r.RuntimeVariantID.UUID()
	case r.RuntimeVariantPresetID != nil:
		return r.RuntimeVariantPresetID.UUID()
	case r.VfolderID != nil:
		return r.VfolderID.UUID()
	case r.IngressGatewayGroupID != nil:
		return r.IngressGatewayGroupID.UUID()
	}
	return uuid.Nil
}

func settings(kind recipe.Kind, raw []byte, refs []recipe.PlacedReference) (recipe.Settings, error) {
	s, err := recipe.UnmarshalStored(kind, raw)
	if err != nil {
		return nil, err
	}
	return recipe.Join(s, slices.Clone(refs))
}

func support(d sqlgen.RecipeDeviceSupport) recipe.DeviceSupport {
	out := recipe.DeviceSupport{
		ID: d.ID, ConfigurationID: d.ConfigurationID, DeviceModelID: d.DeviceModelID, Status: recipe.SupportStatus(d.Status), VerifiedBy: d.VerifiedBy,
	}
	if d.Reason.Valid {
		out.Reason = &d.Reason.String
	}
	if d.VerifiedAt.Valid {
		out.VerifiedAt = &d.VerifiedAt.Time
	}
	return out
}
