package recipe

import (
	"slices"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// RevisionInput is a new revision of a saved recipe. The settings are JSON, read with the kind
// of the recipe.
type RevisionInput struct {
	Common         []byte
	Inputs         []Input
	Configurations []RevisionConfiguration
	Unsupported    []UnsupportedDevice
}

// RevisionConfiguration is a run configuration of a RevisionInput. Settings is nil for none.
type RevisionConfiguration struct {
	Name      string
	Order     int32
	Settings  []byte
	Condition DeviceCondition
}

// Parse reads the settings as a create does and checks the revision of a recipe of the kind
// and scope. Its refusals are of an update of the recipe.
func (in RevisionInput) Parse(kind Kind, scope ScopeType) (Revision, error) {
	out := Revision{Public: scope == ScopePublic, Inputs: slices.Clone(in.Inputs), Unsupported: in.Unsupported}
	var err error
	if out.Common, err = parseAt(errcode.Update, kind, "common: ", in.Common); err != nil {
		return Revision{}, err
	}
	for _, c := range in.Configurations {
		g := Configuration{Name: c.Name, Order: c.Order, Condition: c.Condition}
		if c.Settings != nil {
			if g.Settings, err = parseAt(errcode.Update, kind, "configurations."+c.Name+": ", c.Settings); err != nil {
				return Revision{}, err
			}
		}
		out.Configurations = append(out.Configurations, g)
	}
	if err := out.check(errcode.Update); err != nil {
		return Revision{}, err
	}
	return out, nil
}
