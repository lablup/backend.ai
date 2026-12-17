package agent

import (
	"fmt"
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

// Capacity is the capacity an agent reports for one resource slot, a decimal text.
type Capacity struct {
	SlotName string
	Capacity string
}

// Report is what an agent sends: its name, the time of the observation, the observed columns,
// the capacity of each slot and the installed images. Nothing in it is an API write.
type Report struct {
	Name       string
	ObservedAt time.Time
	Status     Status
	// ResourceGroup is the name of the resource group of the first registration. It is read
	// only when the agent is new: the group of a known agent changes through the API.
	ResourceGroup  string
	Region         *string
	Addr           *string
	PublicHost     *string
	Architecture   string
	Version        string
	ComputePlugins []ComputePlugin
	// Capacities lists every slot the agent has. A slot absent from it is removed when nothing
	// is reserved or used on it. Nil leaves the capacities alone.
	Capacities []Capacity
	Images     *ImageList
	// ResourceVersion is the resourceVersion of the node object an execution environment
	// observed. It is stored with the agent when the report is applied. Empty stores none.
	ResourceVersion string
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
	return nil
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
// environment and the lease it runs under. The write is refused when the lease is not held with that term, so a worker that lost the lease of the
// environment writes nothing.
type EnvironmentWrite struct {
	Environment entity.ExecutionEnvironmentID
	Lease       worker.Lease
	// Expected is the resourceVersion the agent holds before the write. Nil does not check it.
	// The write is refused when the agent holds another one.
	Expected *string
}

// StaleLease is the conflict of a write under a lease that is not held with its term any more.
func StaleLease(lease worker.Lease) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).
		WithMsg(fmt.Sprintf("the lease %s is not held with the term %d by %s", lease.Name, lease.Term, lease.Holder))
}

// VersionMoved is the conflict of a write that expected another resourceVersion than the one the
// agent holds.
func VersionMoved(name string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).
		WithMsg(fmt.Sprintf("the resourceVersion of the agent %s is not the one the write expected", name))
}
