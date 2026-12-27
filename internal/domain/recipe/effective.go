package recipe

import (
	"encoding/json/v2"
	"slices"
)

// Effective is what a run configuration of a revision gives before a request and the values of
// a user.
type Effective struct {
	// Settings are the merged settings. A deleted reference is left out of them.
	Settings Settings
	// DeletedReferences are the paths of the references to deleted entities that are used.
	DeletedReferences []string
	// EmptyInputs are the required inputs nothing gives a value.
	EmptyInputs []string
}

// EffectiveSettings lays a configuration over the common settings and puts the defaults of the
// inputs in, as Merge does, and tells what keeps the result from a create without failing.
func EffectiveSettings(common, configuration Settings, inputs []Input) (Effective, error) {
	m := merger{in: MergeInput{Common: common, Configuration: configuration, Inputs: inputs}}
	layers, err := m.layers(common, configuration)
	if err != nil {
		return Effective{}, err
	}
	merged, err := m.build(layers, nil)
	if err != nil {
		return Effective{}, err
	}
	var out Effective
	for _, name := range merged.missing {
		out.EmptyInputs = append(out.EmptyInputs, inputName(name))
	}
	slices.Sort(out.EmptyInputs)
	raw := merged.tree.raw()
	out.DeletedReferences = deletedPaths(raw, "")
	out.Settings = emptySettings(common)
	if err := json.Unmarshal(raw, out.Settings); err != nil {
		return Effective{}, invalid(err.Error())
	}
	return out, nil
}
