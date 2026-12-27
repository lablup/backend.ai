package recipe

import (
	"fmt"
	"slices"
	"strconv"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// DeviceMarkInput names a device of a run configuration of the current revision.
// DeviceModelID is nil for a CPU configuration.
type DeviceMarkInput struct {
	RecipeID        recipeentity.RecipeID
	ConfigurationID recipeentity.ConfigurationID
	DeviceModelID   *devicemodelentity.DeviceModelID
}

// CheckDevice checks a device that the configuration does not name by its condition: one it
// has no support for, and one of a generic configuration before it is marked. Only a generic
// configuration runs on such a device. It is refused when the revision does not support the
// model, another configuration names it or its memory is below the minimum of the condition.
// memory is that of one device of the model in bytes.
func (r SavedRevision) CheckDevice(c SavedConfiguration, model *devicemodelentity.DeviceModelID, memory int64) error {
	fail := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg("configurations." + c.Name + ": " + msg)
	}
	switch {
	case c.Condition.Type == ConditionCPU:
		return fail("a CPU configuration takes no device model")
	case model == nil:
		return fail("a device model is required")
	case c.Condition.Type == ConditionNamed:
		return fail("the configuration does not name the device model")
	}
	if slices.ContainsFunc(r.Supports, func(s DeviceSupport) bool {
		return s.Status == StatusUnsupported && s.DeviceModelID != nil && *s.DeviceModelID == *model
	}) {
		return fail("the revision does not support the device model")
	}
	if slices.ContainsFunc(r.Configurations, func(o SavedConfiguration) bool {
		return slices.Contains(o.Condition.DeviceModelIDs, *model)
	}) {
		return fail("another configuration names the device model")
	}
	if c.Condition.MinMemory == nil {
		return fmt.Errorf("the generic configuration %s has no minimum memory", c.ID)
	}
	least, err := strconv.ParseInt(c.Condition.MinMemory.Expr, 10, 64)
	if err != nil {
		return fmt.Errorf("read the minimum memory: %w", err)
	}
	if memory < least {
		return fail("the memory of the device model is below the minimum of the configuration")
	}
	return nil
}
