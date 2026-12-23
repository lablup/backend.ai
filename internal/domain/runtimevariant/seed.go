package runtimevariant

import (
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// VariantSeedInput is one runtime variant of a seed file: the id the row has, the fields of a
// create and the two fields a create does not take.
type VariantSeedInput struct {
	ID entity.RuntimeVariantID
	VariantCreateInput
	ReadsVfolderConfigFiles bool
	DefaultModelDefinition  []byte
}

// Validate checks the fields of a create and that the model definition is a JSON object. The
// keys of the definition are read by the deployment rules, which the caller checks.
func (in VariantSeedInput) Validate() error {
	if err := in.VariantCreateInput.Validate(); err != nil {
		return err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(in.DefaultModelDefinition, &obj); err != nil || obj == nil {
		return variantInvalid(errcode.Create, "defaultModelDefinition must be a JSON object")
	}
	return nil
}

// VariantSeedResult is the answer of a seed of one runtime variant. Created: the row was made.
// ExistingID: no row had the id, but this row has the name, so none was made and Variant is it.
// A variant that exists is not changed.
type VariantSeedResult struct {
	Variant    Variant
	Created    bool
	ExistingID *entity.RuntimeVariantID
}

// PresetSeedInput is one runtime variant preset of a seed file: the id and the rank the row has
// and the fields of a create.
type PresetSeedInput struct {
	ID   entity.RuntimeVariantPresetID
	Rank int32
	PresetCreateInput
}

// Validate checks the fields of a create and the rank.
func (in PresetSeedInput) Validate() error {
	if in.Rank < 0 {
		return presetInvalid(errcode.Create, fmt.Sprintf("rank %d is negative", in.Rank))
	}
	return in.PresetCreateInput.Validate()
}

// PresetSeedResult is the answer of a seed of one runtime variant preset. Created: the row was
// made. ExistingID: no row had the id, but this row of the runtime variant has the name, so none
// was made. A preset that exists is not changed.
type PresetSeedResult struct {
	Preset     Preset
	Created    bool
	ExistingID *entity.RuntimeVariantPresetID
}
