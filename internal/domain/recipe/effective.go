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
	// EmptyInputs are the inputs a start has to give a value: the required ones nothing gives a
	// value, and the optional ones that alone fill a value the create cannot do without.
	EmptyInputs []string
}

// CheckRequest checks the values and the request of in, which every configuration shares, and
// writes the request in one form, in place.
func (in MergeInput) CheckRequest() error {
	if _, err := userValues(in.Inputs, in.Values); err != nil {
		return err
	}
	return checkRequest(in.Request)
}

// EffectiveSettings lays a configuration over the common settings, the request of in over it, and
// puts the values of the user and the defaults of the inputs in, as Merge does, and tells what
// keeps the result from a create without failing. A request and values are optional.
func EffectiveSettings(in MergeInput) (Effective, error) {
	values, err := userValues(in.Inputs, in.Values)
	if err != nil {
		return Effective{}, err
	}
	if err := checkRequest(in.Request); err != nil {
		return Effective{}, err
	}
	common := in.Common
	m := merger{in: in}
	layers, _, err := m.layers(common, in.Configuration, in.Request)
	if err != nil {
		return Effective{}, err
	}
	merged, err := m.build(layers, values)
	if err != nil {
		return Effective{}, err
	}
	var out Effective
	for _, name := range merged.missing {
		out.EmptyInputs = append(out.EmptyInputs, inputName(name))
	}
	out.EmptyInputs = append(out.EmptyInputs, merged.needed...)
	slices.Sort(out.EmptyInputs)
	raw := merged.tree.raw()
	out.DeletedReferences = deletedPaths(raw, "")
	out.Settings = emptySettings(common)
	if err := json.Unmarshal(raw, out.Settings); err != nil {
		return Effective{}, invalid(err.Error())
	}
	return out, nil
}
