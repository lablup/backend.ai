package recipe

import (
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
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
func (r *Revision) Check() error { return r.check(errcode.Create) }

// check is Check whose refusals are of the operation op.
func (r *Revision) check(op errcode.Operation) error {
	if r.Common == nil {
		return invalidAt(op, "common: the common settings are missing")
	}
	c := &checker{path: "common: ", op: op}
	r.Common.normalize(c)
	c.deploymentSlots(r.Common)
	c.gpu(r.Common.resources())
	c.inputs(r.Inputs, r.Common, r.Public)
	c.path = "configurations: "
	c.configurations(r.Configurations, r.Common)
	c.modelFolder(r)
	c.unsupported(r.Unsupported, r.Configurations)
	return c.err
}

// modelFolder checks that no input puts the model folder where the recipe also writes a mount:
// Merge gives the input the model mount, and the other mount would be lost.
func (c *checker) modelFolder(r *Revision) {
	common, ok := r.Common.(*ModelDeploymentSettings)
	if !ok {
		return
	}
	for _, g := range r.Configurations {
		override, ok := g.Settings.(*ModelDeploymentSettings)
		if !ok {
			continue
		}
		destination := ""
		var mounts []Mount
		for _, s := range []*ModelDeploymentSettings{common, override} {
			revision := s.InitialRevision
			if revision == nil {
				continue
			}
			mounts = append(mounts, revision.Mounts...)
			if m := revision.ModelMountConfig; m != nil && m.MountDestination != nil {
				destination = *m.MountDestination
			}
		}
		if destination == "" {
			destination = defaultModelDestination
		}
		mounted := slices.ContainsFunc(mounts, func(m Mount) bool {
			return m.MountDestination != nil && *m.MountDestination == destination
		})
		for _, in := range r.Inputs {
			d := in.Target.MountDestination
			c.path = "inputs." + in.Name + ": "
			c.require(!mounted || d == nil || *d != destination,
				"the model folder is mounted there, and configuration "+g.Name+" also writes a mount there")
		}
	}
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
