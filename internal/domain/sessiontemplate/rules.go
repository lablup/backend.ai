package sessiontemplate

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// Limits of a template.
const (
	MaxNameLength            = 128
	MaxTagLength             = 64
	MaxRoleLength            = 16
	MaxEnvironKeyLength      = 256
	MaxBootstrapScriptLength = 65536
	MaxKernelGroups          = 16
	MaxAgents                = 100
	MaxIngressFrontends      = 100
	MaxAppNameLength         = 256
	// MaxBulkItems is the number of items a partial bulk operation takes at most.
	MaxBulkItems = 100
	// MainRole is the role of the group every template has once.
	MainRole = "main"
)

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// CreateInput is the input of a create. The owner is UserID, or the acting user when it is nil;
// ProjectID is the project of the template, if any.
type CreateInput struct {
	Name            string
	UserID          *entity.UserID
	ProjectID       *entity.ProjectID
	SessionType     string
	ClusterMode     string
	Tag             *string
	ResourceGroupID *entity.ResourceGroupID
	AgentIDs        []entity.AgentID
	KernelGroups    []KernelGroup
	// IngressFrontends is nil when the input does not specify them.
	IngressFrontends []IngressFrontend
}

// Validate checks what the input alone shows. What needs the database (the references and the
// permission to read them) is checked by the store.
func (in CreateInput) Validate() error {
	op := errcode.Create
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
	}
	if err := checkSessionType(op, in.SessionType); err != nil {
		return err
	}
	if err := checkClusterMode(op, in.ClusterMode); err != nil {
		return err
	}
	if err := checkTag(op, in.Tag); err != nil {
		return err
	}
	if err := checkAgents(op, in.AgentIDs); err != nil {
		return err
	}
	if err := checkFrontends(op, in.IngressFrontends); err != nil {
		return err
	}
	return CheckKernelGroups(op, in.KernelGroups)
}

// UpdateInput is the input of an update: a field left out stays. A null tag or resource group
// is cleared, and KernelGroups, when given, replaces every group. A list of IngressFrontends
// replaces the stored one, and null makes the template not specify them.
type UpdateInput struct {
	Name            *string
	SessionType     *string
	ClusterMode     *string
	Tag             patch.Value[string]
	ResourceGroupID patch.Value[entity.ResourceGroupID]
	AgentIDs        []entity.AgentID
	// SetAgents tells that AgentIDs is given, an empty list included.
	SetAgents        bool
	KernelGroups     []KernelGroup
	IngressFrontends patch.Value[[]IngressFrontend]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.SessionType == nil && in.ClusterMode == nil && in.Tag.IsOmitted() &&
		in.ResourceGroupID.IsOmitted() && !in.SetAgents && in.KernelGroups == nil && in.IngressFrontends.IsOmitted()
}

// NamesReferences reports whether the input names an entity the acting user has to be able to
// read: a resource group, an agent, an image or a virtual folder.
func (in UpdateInput) NamesReferences() bool {
	if _, ok := in.ResourceGroupID.Get(); ok || len(in.AgentIDs) > 0 {
		return true
	}
	for _, g := range in.KernelGroups {
		if g.ImageID != nil || len(g.Mounts) > 0 {
			return true
		}
	}
	return false
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	op := errcode.Update
	if in.Name != nil {
		if n := utf8.RuneCountInString(*in.Name); n < 1 || n > MaxNameLength {
			return invalid(op, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
		}
	}
	if in.SessionType != nil {
		if err := checkSessionType(op, *in.SessionType); err != nil {
			return err
		}
	}
	if in.ClusterMode != nil {
		if err := checkClusterMode(op, *in.ClusterMode); err != nil {
			return err
		}
	}
	if t, ok := in.Tag.Get(); ok {
		if err := checkTag(op, &t); err != nil {
			return err
		}
	}
	if err := checkAgents(op, in.AgentIDs); err != nil {
		return err
	}
	if list, ok := in.IngressFrontends.Get(); ok {
		if err := checkFrontends(op, list); err != nil {
			return err
		}
	}
	if in.KernelGroups != nil {
		return CheckKernelGroups(op, in.KernelGroups)
	}
	return nil
}

// UpdateItem is one session template of a partial bulk update.
type UpdateItem struct {
	ID    entity.SessionTemplateID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.SessionTemplateID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func checkSessionType(op errcode.Operation, v string) error {
	switch v {
	case SessionInteractive, SessionBatch, SessionInference, SessionSystem:
		return nil
	}
	return invalid(op, fmt.Sprintf("%q is not a session type", v))
}

func checkClusterMode(op errcode.Operation, v string) error {
	if v != ClusterSingleNode && v != ClusterMultiNode {
		return invalid(op, fmt.Sprintf("%q is not a cluster mode", v))
	}
	return nil
}

func checkTag(op errcode.Operation, tag *string) error {
	if tag != nil && utf8.RuneCountInString(*tag) > MaxTagLength {
		return invalid(op, fmt.Sprintf("tag has more than %d characters", MaxTagLength))
	}
	return nil
}

func checkAgents(op errcode.Operation, ids []entity.AgentID) error {
	if len(ids) > MaxAgents {
		return invalid(op, fmt.Sprintf("%d agents, over the limit %d", len(ids), MaxAgents))
	}
	return nil
}

// checkFrontends checks that each item names an app and a group, and each app once. Whether
// a session has the app is checked when one is created.
func checkFrontends(op errcode.Operation, list []IngressFrontend) error {
	if len(list) > MaxIngressFrontends {
		return invalid(op, fmt.Sprintf("%d ingress frontends, over the limit %d", len(list), MaxIngressFrontends))
	}
	seen := make(map[string]struct{}, len(list))
	for i, f := range list {
		if n := utf8.RuneCountInString(f.AppName); n < 1 || n > MaxAppNameLength {
			return invalid(op, fmt.Sprintf("ingressFrontends.%d: appName has %d characters, outside 1 to %d", i, n, MaxAppNameLength))
		}
		if f.GroupID == nil {
			return invalid(op, fmt.Sprintf("ingressFrontends.%d: an ingress gateway group is required", i))
		}
		if _, ok := seen[f.AppName]; ok {
			return invalid(op, fmt.Sprintf("ingressFrontends.%d: app %s is named twice", i, f.AppName))
		}
		seen[f.AppName] = struct{}{}
	}
	return nil
}

func isRole(s string) bool { return regexp.MustCompile(`^[a-z][a-z0-9_-]*$`).MatchString(s) }

func isEnvironKey(s string) bool {
	return regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(s)
}

// CheckKernelGroups checks the kernel groups of a create or an update: the roles are names and
// differ, the role main is once and has one replica, and each group is valid.
func CheckKernelGroups(op errcode.Operation, groups []KernelGroup) error {
	if len(groups) == 0 || len(groups) > MaxKernelGroups {
		return invalid(op, fmt.Sprintf("a template has 1 to %d kernel groups", MaxKernelGroups))
	}
	var roles []string
	for _, g := range groups {
		if !isRole(g.Role) || len(g.Role) > MaxRoleLength {
			return invalid(op, fmt.Sprintf("role %q is not a name of 1 to %d lower case characters", g.Role, MaxRoleLength))
		}
		if slices.Contains(roles, g.Role) {
			return invalid(op, fmt.Sprintf("role %q is given twice", g.Role))
		}
		roles = append(roles, g.Role)
		if err := checkGroup(op, g); err != nil {
			return err
		}
	}
	main := slices.IndexFunc(groups, func(g KernelGroup) bool { return g.Role == MainRole })
	switch {
	case main < 0:
		return invalid(op, "exactly one kernel group has the role main")
	case groups[main].ReplicaCount != 1:
		return invalid(op, "the replica count of the group main is 1")
	}
	return nil
}

func checkGroup(op errcode.Operation, g KernelGroup) error {
	if g.ReplicaCount < 1 {
		return invalid(op, "replicaCount is at least 1")
	}
	if g.Shmem != nil && *g.Shmem < 0 {
		return invalid(op, "shmem is not negative")
	}
	if g.BootstrapScript != nil && utf8.RuneCountInString(*g.BootstrapScript) > MaxBootstrapScriptLength {
		return invalid(op, fmt.Sprintf("the bootstrap script is over %d characters", MaxBootstrapScriptLength))
	}
	var keys []string
	for _, e := range g.Environ {
		if len(e.Key) > MaxEnvironKeyLength || !isEnvironKey(e.Key) {
			return invalid(op, fmt.Sprintf("%q is not an environment variable name", e.Key))
		}
		if slices.Contains(keys, e.Key) {
			return invalid(op, fmt.Sprintf("environment variable %s is given twice", e.Key))
		}
		keys = append(keys, e.Key)
	}
	var slots []string
	for _, s := range g.ResourceSlots {
		if q, ok := new(big.Rat).SetString(s.Quantity); !ok || q.Sign() < 0 {
			return invalid(op, fmt.Sprintf("the quantity of %s is not a non-negative number", s.SlotName))
		}
		if s.SlotName == "" || slices.Contains(slots, s.SlotName) {
			return invalid(op, fmt.Sprintf("slot %q is empty or given twice", s.SlotName))
		}
		slots = append(slots, s.SlotName)
	}
	return checkMounts(op, g.Mounts)
}

func checkMounts(op errcode.Operation, mounts []Mount) error {
	var dests []string
	for _, m := range mounts {
		d := m.MountDestination
		if !strings.HasPrefix(d, "/") || d == "/" || slices.Contains(strings.Split(d, "/"), "..") {
			return invalid(op, fmt.Sprintf("mount destination %q is not an absolute path inside the container", d))
		}
		if ReservedMountDestination(d) {
			return invalid(op, fmt.Sprintf("mount destination %s is a reserved path, or lies under or above one", d))
		}
		if slices.Contains(dests, d) {
			return invalid(op, fmt.Sprintf("mount destination %s is given twice", d))
		}
		dests = append(dests, d)
		if m.Permission != nil && *m.Permission != "ro" && *m.Permission != "rw" {
			return invalid(op, fmt.Sprintf("mount permission %q is not ro or rw", *m.Permission))
		}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each template once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.SessionTemplateID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no session template is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d session templates are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.SessionTemplateID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("session template %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeNotDeleted is the conflict of the purge of a template that is not deleted.
func PurgeNotDeleted() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("only a deleted session template is purged")
}
