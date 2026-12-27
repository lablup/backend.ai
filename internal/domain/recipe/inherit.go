package recipe

import (
	"slices"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// Inherited are the supports of previous, the revision of the number before, that
// each configuration of the checked r keeps, by its name. A configuration keeps them when the
// common settings, the inputs and its own settings say what those of the configuration of the
// same name in previous say, for the devices its condition takes. A generic condition also has
// to be the same, the least memory included.
func (r Revision) Inherited(previous SavedRevision) (map[string][]DeviceSupport, error) {
	out := map[string][]DeviceSupport{}
	if same, err := Equal(r.Common, previous.Common); err != nil || !same {
		return out, err
	}
	if same, err := EqualInputs(r.Inputs, previous.Inputs); err != nil || !same {
		return out, err
	}
	for _, g := range r.Configurations {
		i := slices.IndexFunc(previous.Configurations, func(p SavedConfiguration) bool { return p.Name == g.Name })
		if i < 0 {
			continue
		}
		p := previous.Configurations[i]
		same, err := Equal(g.Settings, p.Settings)
		if err != nil {
			return nil, err
		}
		generic := g.Condition.Type == ConditionGeneric || p.Condition.Type == ConditionGeneric
		if !same || (generic && !g.Condition.Equal(p.Condition)) {
			continue
		}
		for _, s := range previous.Supports {
			if s.ConfigurationID != nil && *s.ConfigurationID == p.ID && r.takes(g.Condition, s.DeviceModelID) {
				out[g.Name] = append(out[g.Name], s)
			}
		}
	}
	return out, nil
}

// takes reports whether a configuration of condition d runs on the device model, nil for the
// CPU. A generic condition takes no model another configuration names or r does not run on.
func (r Revision) takes(d DeviceCondition, model *devicemodelentity.DeviceModelID) bool {
	switch d.Type {
	case ConditionNamed:
		return model != nil && slices.Contains(d.DeviceModelIDs, *model)
	case ConditionCPU:
		return model == nil
	case ConditionGeneric:
	}
	return model != nil &&
		!slices.ContainsFunc(r.Unsupported, func(u UnsupportedDevice) bool { return u.DeviceModelID == *model }) &&
		!slices.ContainsFunc(r.Configurations, func(g Configuration) bool {
			return slices.Contains(g.Condition.DeviceModelIDs, *model)
		})
}
