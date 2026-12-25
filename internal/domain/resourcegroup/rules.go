package resourcegroup

import (
	"fmt"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxNameLength, MaxDescriptionLength and MaxNetworkDriverLength are the sizes of the
// `resource_groups.name`, `resource_groups.description` and `resource_groups.network_driver`
// columns in characters.
const (
	MaxNameLength          = 64
	MaxDescriptionLength   = 512
	MaxNetworkDriverLength = 64
)

// MaxNodeLabelValues is the number of node label values a resource group selects at most.
const MaxNodeLabelValues = 100

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create. A nil field takes the default of the column, and a
// nil SchedulingProfileID the default scheduling profile.
type CreateInput struct {
	Name                string
	Description         *string
	IsActive            *bool
	IsPublic            *bool
	IsDefault           *bool
	UseHostNetwork      *bool
	NetworkDriver       *string
	SchedulingProfileID *entity.SchedulingProfileID
	SessionProfileID    *entity.SessionProfileID
	AllowedSessionTypes []SessionType
	// ExecutionEnvironmentID is the cluster of the group. nil is none.
	ExecutionEnvironmentID *entity.ExecutionEnvironmentID
	// NodeLabelValues are the node label values of the cluster, in order.
	NodeLabelValues []string
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := checkName(in.Name); err != nil {
		return err
	}
	if err := checkDescription(errcode.Create, in.Description); err != nil {
		return err
	}
	if err := checkNetworkDriver(errcode.Create, in.NetworkDriver); err != nil {
		return err
	}
	if err := checkNodeLabelValues(errcode.Create, in.NodeLabelValues, in.ExecutionEnvironmentID != nil); err != nil {
		return err
	}
	return checkSessionTypes(errcode.Create, in.AllowedSessionTypes)
}

// UpdateInput is the input of an update. A field left out stays; a description, a network
// driver and a session profile set to null are cleared. The name is not changed.
type UpdateInput struct {
	Description         patch.Value[string]
	IsActive            *bool
	IsPublic            *bool
	IsDefault           *bool
	UseHostNetwork      *bool
	NetworkDriver       patch.Value[string]
	SchedulingProfileID *entity.SchedulingProfileID
	SessionProfileID    patch.Value[entity.SessionProfileID]
	AllowedSessionTypes []SessionType
	// ExecutionEnvironmentID is the cluster of the group. null takes the group out of its cluster.
	ExecutionEnvironmentID patch.Value[entity.ExecutionEnvironmentID]
	// NodeLabelValues replaces the node label values. nil keeps them while the cluster stays.
	NodeLabelValues []string
}

// SetsCluster reports whether the input sets the cluster or the node label values.
func (in UpdateInput) SetsCluster() bool {
	return !in.ExecutionEnvironmentID.IsOmitted() || in.NodeLabelValues != nil
}

// SetsProfile reports whether the input sets the scheduling profile or the session profile,
// which only a superadmin may change.
func (in UpdateInput) SetsProfile() bool {
	return in.SchedulingProfileID != nil || !in.SessionProfileID.IsOmitted()
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Description.IsOmitted() && in.IsActive == nil && in.IsPublic == nil && in.IsDefault == nil &&
		in.UseHostNetwork == nil && in.NetworkDriver.IsOmitted() && in.SchedulingProfileID == nil && in.SessionProfileID.IsOmitted() &&
		in.AllowedSessionTypes == nil && !in.SetsCluster()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if d, ok := in.Description.Get(); ok {
		if err := checkDescription(errcode.Update, &d); err != nil {
			return err
		}
	}
	if d, ok := in.NetworkDriver.Get(); ok {
		if err := checkNetworkDriver(errcode.Update, &d); err != nil {
			return err
		}
	}
	if err := checkNodeLabelValues(errcode.Update, in.NodeLabelValues, !in.ExecutionEnvironmentID.IsNull()); err != nil {
		return err
	}
	return checkSessionTypes(errcode.Update, in.AllowedSessionTypes)
}

// UpdateItem is one resource group of a partial bulk update.
type UpdateItem struct {
	ID    entity.ResourceGroupID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ResourceGroupID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkName(name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(errcode.Create, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
	}
	return nil
}

func checkDescription(op errcode.Operation, d *string) error {
	if d == nil {
		return nil
	}
	if n := utf8.RuneCountInString(*d); n > MaxDescriptionLength {
		return invalid(op, fmt.Sprintf("description has %d characters, over the limit %d", n, MaxDescriptionLength))
	}
	return nil
}

// IsNetworkDriverName reports whether the name matches ^[a-z0-9][a-z0-9._-]*$.
func IsNetworkDriverName(name string) bool {
	for i, c := range name {
		lower := c >= 'a' && c <= 'z'
		digit := c >= '0' && c <= '9'
		if !lower && !digit && (i == 0 || (c != '.' && c != '_' && c != '-')) {
			return false
		}
	}
	return name != ""
}

func checkNetworkDriver(op errcode.Operation, d *string) error {
	if d == nil {
		return nil
	}
	if n := utf8.RuneCountInString(*d); n < 1 || n > MaxNetworkDriverLength {
		return invalid(op, fmt.Sprintf("network driver has %d characters, outside 1 to %d", n, MaxNetworkDriverLength))
	}
	if !IsNetworkDriverName(*d) {
		return invalid(op, "network driver is not a lowercase name of letters, digits, dot, underscore and hyphen")
	}
	return nil
}

// IsNodeLabelValue reports whether the value is a Kubernetes label value that is not empty: 1 to
// 63 letters, digits, dots, underscores and hyphens, starting and ending with a letter or digit.
func IsNodeLabelValue(v string) bool {
	return regexp.MustCompile(`^[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$`).MatchString(v)
}

// checkNodeLabelValues rejects values without a cluster, over the limit, repeated or not a
// Kubernetes label value.
func checkNodeLabelValues(op errcode.Operation, values []string, cluster bool) error {
	switch {
	case len(values) > 0 && !cluster:
		return invalid(op, "node label values need an execution environment")
	case len(values) > MaxNodeLabelValues:
		return invalid(op, fmt.Sprintf("%d node label values are named, over the limit %d", len(values), MaxNodeLabelValues))
	}
	for i, v := range values {
		if !IsNodeLabelValue(v) {
			return invalid(op, fmt.Sprintf("%q is not a node label value", v))
		}
		if slices.Contains(values[:i], v) {
			return invalid(op, fmt.Sprintf("node label value %q is named twice", v))
		}
	}
	return nil
}

// checkSessionTypes rejects an empty list that is given and a type that is repeated or not
// one of the three.
func checkSessionTypes(op errcode.Operation, types []SessionType) error {
	if types == nil {
		return nil
	}
	if len(types) == 0 {
		return invalid(op, "allowed session types need at least one type")
	}
	for i, t := range types {
		if t != SessionInteractive && t != SessionBatch && t != SessionInference {
			return invalid(op, fmt.Sprintf("%q is not a session type a resource group takes", string(t)))
		}
		if slices.Contains(types[:i], t) {
			return invalid(op, fmt.Sprintf("session type %q is named twice", string(t)))
		}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each resource group once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ResourceGroupID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no resource group is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d resource groups are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ResourceGroupID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("resource group %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeBlocked is the conflict of a purge of a resource group that has an execution environment,
// or that agents, sessions, kernels, deployments, deployment revisions or session templates
// still name.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("an agent, a session, a deployment, a deployment revision or a session template still uses the resource group, or it has an execution environment (set executionEnvironmentId to null first)")
}
