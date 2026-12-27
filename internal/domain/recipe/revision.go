package recipe

import (
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Revision is what one revision of a recipe holds.
type Revision struct {
	// Public is true for a revision of a public recipe.
	Public         bool
	Common         Settings
	Inputs         []Input
	Configurations []Configuration
	Unsupported    []UnsupportedDevice
}

// Check checks the revision and writes each value in one form, in place. The error names the
// item: common, inputs.<name>, configurations.<name> or unsupported.<index>.
func (r *Revision) Check() error {
	if r.Common == nil {
		return invalid("common: the common settings are missing")
	}
	c := &checker{path: "common: "}
	r.Common.normalize(c)
	c.gpu(r.Common.resources())
	c.inputs(r.Inputs, r.Common, r.Public)
	c.path = "configurations: "
	c.configurations(r.Configurations, r.Common)
	c.unsupported(r.Unsupported, r.Configurations)
	return c.err
}

func (c *checker) unsupported(devices []UnsupportedDevice, configurations []Configuration) {
	for i, d := range devices {
		c.path = fmt.Sprintf("unsupported.%d: ", i)
		c.require(d.DeviceModelID.UUID() != uuid.Nil, "no device model is named")
		c.require(strings.TrimSpace(d.Reason) != "", "the reason is missing")
		c.require(!slices.ContainsFunc(devices[:i], func(o UnsupportedDevice) bool {
			return o.DeviceModelID == d.DeviceModelID
		}), "the device model is given twice")
		c.require(!slices.ContainsFunc(configurations, func(g Configuration) bool {
			return slices.Contains(g.Condition.DeviceModelIDs, d.DeviceModelID)
		}), "a run configuration names the device model")
	}
}
