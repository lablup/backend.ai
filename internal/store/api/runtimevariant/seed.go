package runtimevariantstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/runtimevariant/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Seed makes the runtime variant of a seed file with the id of the file and its node in the
// public scope. A row with that id is left as it is. With none, a row of the same name (one made
// by an operator or carried from a main database under another id) is left as it is and returned
// in ExistingID. It runs as the worker (pipeline.WriteAsWorker): no acting user, gate decision or
// audit entry. A second run changes nothing.
func (s *VariantStore) Seed(ctx context.Context, in runtimevariant.VariantSeedInput) (runtimevariant.VariantSeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, variantSeed{s: s, in: in})
}

// MissingVariants returns the ids of ids that no runtime variant has.
func (s *VariantStore) MissingVariants(ctx context.Context, ids []entity.RuntimeVariantID) ([]entity.RuntimeVariantID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	found, err := pipeline.ReadPublic(ctx, s.std.Pipeline, existingVariantsRead{q: s.q, ids: raw})
	if err != nil {
		return nil, db.TranslateError(err, runtimevariant.VariantType(), errcode.Read)
	}
	have := make(map[entity.RuntimeVariantID]bool, len(found))
	for _, id := range found {
		have[id] = true
	}
	var out []entity.RuntimeVariantID
	for _, id := range ids {
		if !have[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// existingVariantsRead reads which variant ids exist, for the check before a seed.
type existingVariantsRead struct {
	q   *sqlgen.Queries
	ids []uuid.UUID
}

func (existingVariantsRead) Operation() rbac.Operation {
	return runtimevariant.VariantGetOperation().Operation
}

func (existingVariantsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r existingVariantsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]entity.RuntimeVariantID, error) {
	return r.q.ListExistingRuntimeVariantIDs(ctx, tx, r.ids)
}

type variantSeed struct {
	s  *VariantStore
	in runtimevariant.VariantSeedInput
}

func (w variantSeed) Write(ctx context.Context, tx pgx.Tx) (runtimevariant.VariantSeedResult, error) {
	var zero runtimevariant.VariantSeedResult
	if err := w.in.Validate(); err != nil {
		return zero, err
	}
	q := w.s.q
	cur, found, err := db.Optional(q.GetRuntimeVariant(ctx, tx, w.in.ID))
	if err != nil {
		return zero, db.TranslateError(err, runtimevariant.VariantType(), errcode.Create)
	}
	if found {
		return runtimevariant.VariantSeedResult{Variant: toVariant(cur)}, nil
	}
	ids, err := q.LookupRuntimeVariantIDByName(ctx, tx, w.in.Name)
	if err != nil {
		return zero, db.TranslateError(err, runtimevariant.VariantType(), errcode.Create)
	}
	if len(ids) > 0 {
		other, err := w.s.rows.Read(ctx, tx, ids[0], errcode.Create)
		if err != nil {
			return zero, err
		}
		return runtimevariant.VariantSeedResult{Variant: other, ExistingID: &ids[0]}, nil
	}
	v, err := row.Create(ctx, w.s.graph, tx, variantSeedSpec{
		variantCreateSpec: variantCreateSpec{q: q, public: w.s.public}, in: w.in,
	})
	if err != nil {
		return zero, err
	}
	return runtimevariant.VariantSeedResult{Variant: v, Created: true}, nil
}

// variantSeedSpec is variantCreateSpec with the row of a seed file.
type variantSeedSpec struct {
	variantCreateSpec
	in runtimevariant.VariantSeedInput
}

func (c variantSeedSpec) Insert(ctx context.Context, tx pgx.Tx) (runtimevariant.Variant, error) {
	created, err := c.q.CreateRuntimeVariantSeed(ctx, tx, sqlgen.CreateRuntimeVariantSeedParams{
		ID: c.in.ID, Name: c.in.Name, Description: text(c.in.Description),
		ReadsVfolderConfigFiles: c.in.ReadsVfolderConfigFiles, DefaultModelDefinition: c.in.DefaultModelDefinition,
	})
	if err != nil {
		return runtimevariant.Variant{}, db.TranslateError(err, runtimevariant.VariantType(), errcode.Create)
	}
	return toVariant(created), nil
}

// Seed makes the runtime variant preset of a seed file with the id and the rank of the file and
// its node in the public scope; in.RuntimeVariantID is the variant the preset goes to. A row with
// that id is left as it is, and so is a row of the same name in the runtime variant (returned in
// ExistingID), which is the other unique key of the table. It runs as the worker
// (pipeline.WriteAsWorker). A second run changes nothing.
func (s *PresetStore) Seed(ctx context.Context, in runtimevariant.PresetSeedInput) (runtimevariant.PresetSeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, presetSeed{s: s, in: in})
}

type presetSeed struct {
	s  *PresetStore
	in runtimevariant.PresetSeedInput
}

func (w presetSeed) Write(ctx context.Context, tx pgx.Tx) (runtimevariant.PresetSeedResult, error) {
	var zero runtimevariant.PresetSeedResult
	if err := w.in.Validate(); err != nil {
		return zero, err
	}
	q := w.s.q
	cur, found, err := db.Optional(q.GetRuntimeVariantPreset(ctx, tx, w.in.ID))
	if err != nil {
		return zero, db.TranslateError(err, runtimevariant.PresetType(), errcode.Create)
	}
	if found {
		return runtimevariant.PresetSeedResult{Preset: toPreset(cur)}, nil
	}
	ids, err := q.LookupRuntimeVariantPresetIDByName(ctx, tx, sqlgen.LookupRuntimeVariantPresetIDByNameParams{
		RuntimeVariantID: w.in.RuntimeVariantID, Name: w.in.Name,
	})
	if err != nil {
		return zero, db.TranslateError(err, runtimevariant.PresetType(), errcode.Create)
	}
	if len(ids) > 0 {
		other, err := w.s.rows.Read(ctx, tx, ids[0], errcode.Create)
		if err != nil {
			return zero, err
		}
		return runtimevariant.PresetSeedResult{Preset: other, ExistingID: &ids[0]}, nil
	}
	v, err := row.Create(ctx, w.s.graph, tx, presetSeedSpec{
		presetCreateSpec: presetCreateSpec{q: q, public: w.s.public}, in: w.in,
	})
	if err != nil {
		return zero, err
	}
	return runtimevariant.PresetSeedResult{Preset: v, Created: true}, nil
}

// presetSeedSpec is presetCreateSpec with the row of a seed file.
type presetSeedSpec struct {
	presetCreateSpec
	in runtimevariant.PresetSeedInput
}

func (c presetSeedSpec) Insert(ctx context.Context, tx pgx.Tx) (runtimevariant.Preset, error) {
	in := c.in
	created, err := c.q.CreateRuntimeVariantPresetSeed(ctx, tx, sqlgen.CreateRuntimeVariantPresetSeedParams{
		ID:                in.ID,
		RuntimeVariantID:  in.RuntimeVariantID,
		Name:              in.Name,
		Description:       text(in.Description),
		Rank:              in.Rank,
		PresetTarget:      string(in.Target),
		ValueType:         string(in.ValueType),
		DefaultValue:      text(in.DefaultValue),
		Key:               in.Key,
		Required:          in.Required,
		AddedVersion:      text(in.AddedVersion),
		DeprecatedVersion: text(in.DeprecatedVersion),
		Category:          text(in.Category),
		DisplayName:       text(in.DisplayName),
		UiOption:          in.UIOption,
	})
	if err != nil {
		return runtimevariant.Preset{}, db.TranslateError(err, runtimevariant.PresetType(), errcode.Create)
	}
	return toPreset(sqlgen.GetRuntimeVariantPresetRow(created)), nil
}
