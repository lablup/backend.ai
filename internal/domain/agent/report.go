package agent

import (
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// MaxReportImages is the number of images one report carries.
const MaxReportImages = 10000

// ImageRef names an image an agent has: the name of the image and its architecture.
type ImageRef struct {
	Name         string
	Architecture string
}

// ImageListMode is how a report applies its image list.
type ImageListMode int

// The modes. A full list replaces the images of the agent, a removal deletes the listed ones.
const (
	ImagesFull ImageListMode = iota
	ImagesRemoved
)

// ImageList is the images a report carries. A report with no ImageList leaves the images alone.
type ImageList struct {
	Mode   ImageListMode
	Images []ImageRef
}

// Devices is what an agent observes of the devices behind a slot: the number of devices and the
// memory of one device, a decimal text, and the number of devices that several claims can share.
// The scheduler places a request of whole devices and a share of one device's memory by them: a
// share goes only to an agent with a shareable device.
type Devices struct {
	Count     int32
	Memory    string
	Shareable int32
}

// Capacity is the capacity an agent reports for one resource slot, a decimal text. Devices is
// set for the slot of a device whose memory is the slot (cuda.mem), and nil for the other slots.
type Capacity struct {
	SlotName string
	Capacity string
	Devices  *Devices
}

// Device is one device of a node as a driver publishes it. UUID, Model and Generation are empty
// when the driver reports none.
type Device struct {
	UUID   string
	Driver string
	Pool   string
	Name   string
	Model  string
	// Generation is the architecture of the device model.
	Generation string
	// Memory is the memory of the device in bytes, a decimal text.
	Memory    string
	Shareable bool
	// Attributes is the JSON object of every attribute of the device.
	Attributes []byte
}

// DevicePool names a pool of devices of a driver.
type DevicePool struct {
	Driver string
	Name   string
}

// DeviceList is the devices a report carries. A device of a pool of UnknownPools is not known:
// the report neither lists it nor says that it is gone.
type DeviceList struct {
	Devices      []Device
	UnknownPools []DevicePool
}

// Report is what an agent sends: its name, the time of the observation, the observed columns,
// the capacity of each slot, the devices and the installed images. Nothing in it is an API write.
type Report struct {
	Name       string
	ObservedAt time.Time
	Status     Status
	// ResourceGroup is the name of the resource group of the first registration. It is read
	// only when the agent is new: the group of a known agent changes through the API.
	ResourceGroup string
	// NodeLabelValue is the value of the node label key of the cluster on the node, nil for a
	// report that is not of a node of a cluster with a key.
	NodeLabelValue *string
	Region         *string
	Addr           *string
	PublicHost     *string
	Architecture   string
	Version        string
	ComputePlugins []ComputePlugin
	// Capacities lists every slot the agent has. A slot absent from it is removed when nothing
	// is reserved or used on it. Nil leaves the capacities alone.
	Capacities []Capacity
	// DeviceList lists the devices of the node. Nil leaves the devices alone.
	DeviceList *DeviceList
	Images     *ImageList
}

// Validate checks the report.
func (r Report) Validate() error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case strings.TrimSpace(r.Name) == "":
		return invalid("the report has no agent name")
	case len(r.Name) > 320:
		return invalid("the agent name is over 320 characters")
	case r.ObservedAt.IsZero():
		return invalid("the report has no observation time")
	case !r.Status.Valid() || r.Status == StatusLost:
		return invalid(fmt.Sprintf("an agent reports alive, restarting or terminated, not %q", r.Status))
	case r.Architecture == "" || r.Version == "":
		return invalid("the report has no architecture or version")
	case r.Images != nil && len(r.Images.Images) > MaxReportImages:
		return invalid("the report lists too many images")
	}
	for _, c := range r.Capacities {
		if d := c.Devices; d != nil {
			if d.Count < 1 || !positiveDecimal(d.Memory) {
				return invalid(fmt.Sprintf("the slot %s reports devices without a positive count and memory", c.SlotName))
			}
			if d.Shareable < 0 || d.Shareable > d.Count {
				return invalid(fmt.Sprintf("the slot %s reports shareable devices outside 0 and the count of devices", c.SlotName))
			}
		}
	}
	if r.DeviceList != nil {
		for _, d := range r.DeviceList.Devices {
			if d.Driver == "" || d.Pool == "" || d.Name == "" || !positiveDecimal(d.Memory) {
				return invalid("a device has no driver, pool, name or positive memory")
			}
		}
	}
	return nil
}

func positiveDecimal(s string) bool {
	q, ok := new(big.Rat).SetString(s)
	return ok && q.Sign() > 0
}

// ReportResult is what a report did.
type ReportResult struct {
	// Registered is true when the report made the agent.
	Registered bool
	// Applied is false for a report older than the stored observation, which changes nothing.
	Applied bool
	// StatusChanged is true when the report changed the status of the agent.
	StatusChanged bool
}

// EnvironmentWrite is the right of an execution environment to write the report of a node: the
// environment, the lease it runs under and the resource group of an environment without a node
// label key (nil when none belongs to it). The write is
// refused when the lease is not held with that term, so a worker that lost the lease of the
// environment writes nothing. The report names no resource group: the environment decides it.
type EnvironmentWrite struct {
	Environment   entity.ExecutionEnvironmentID
	Lease         worker.Lease
	ResourceGroup *entity.ResourceGroupID
}

// StaleLease is the conflict of a write under a lease that is not held with its term any more.
func StaleLease(lease worker.Lease) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).
		WithMsg(fmt.Sprintf("the lease %s is not held with the term %d by %s", lease.Name, lease.Term, lease.Holder))
}
