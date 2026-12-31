package sessiontemplateapi

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

func invalid(msg string) error {
	return errcode.NewEntity(session.Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg)
}

// Apply returns the session create with the values of t where the request gives none. A value
// the request gives wins; the result has no SessionTemplateID, so it is the input a request
// that entered the same values directly makes.
//
// The kernel groups of the template are the groups of the session. A top level kernel group
// value of the request (image, device model, resources, shmem, environment, mounts, ports, bootstrap script)
// replaces that value of every group; a list (resources, environment, mounts, ports) is
// replaced as a whole, not merged by key. A request with clusterSize makes the main group of
// the template the main group and the sub group of clusterSize - 1 replicas, both with the
// settings of the template main group. A request with kernelGroups keeps its own groups and
// the template gives none.
func Apply(t sessiontemplate.SessionTemplate, in session.CreateInput) (session.CreateInput, error) {
	in.SessionTemplateID = nil
	kind, err := kindOf(t, in.Kind)
	if err != nil {
		return in, err
	}
	in.Kind = kind
	if in.ClusterMode == nil {
		mode := session.ClusterMode(t.ClusterMode)
		in.ClusterMode = &mode
	}
	if in.Tag == nil {
		in.Tag = t.Tag
	}
	if in.ResourceGroupID == nil {
		in.ResourceGroupID = t.ResourceGroupID
	}
	if len(in.AgentIDs) == 0 {
		in.AgentIDs = t.AgentIDs
	}
	// A list of the request, an empty one too, replaces that of the template.
	if in.IngressFrontends == nil && t.IngressFrontends != nil {
		if in.IngressFrontends, err = frontendsOf(t.IngressFrontends); err != nil {
			return in, err
		}
	}
	groups, err := groupsOf(t, in.KernelGroup, in.ClusterSize)
	if err != nil {
		return in, err
	}
	if len(in.KernelGroups) == 0 {
		in.KernelGroups, in.KernelGroup, in.ClusterSize = groups, session.KernelGroupInput{}, nil
	}
	if *in.Kind == session.KindBatch && in.Batch == nil {
		startup := startupOf(t)
		if startup == nil {
			return in, invalid("the session template has no startup command for a batch session")
		}
		in.Batch = &session.BatchInput{StartupCommand: *startup}
	}
	return in, nil
}

// kindOf is the kind the request gives, or the session type of the template. A create makes an
// interactive or a batch session only.
func kindOf(t sessiontemplate.SessionTemplate, given *session.Kind) (*session.Kind, error) {
	if given != nil {
		return given, nil
	}
	kind := session.Kind(t.SessionType)
	if kind != session.KindInteractive && kind != session.KindBatch {
		return nil, invalid(fmt.Sprintf("a session of the type %s is not created from a template", t.SessionType))
	}
	return &kind, nil
}

// groupsOf converts the kernel groups of the template, with the values the request gives on the
// top level put on every group. A cluster size gives the main group and the sub group of the
// template main group instead.
func groupsOf(t sessiontemplate.SessionTemplate, top session.KernelGroupInput, size *int32) ([]session.KernelGroupInput, error) {
	var groups []session.KernelGroupInput
	for _, g := range t.KernelGroups {
		out := override(groupInput(g), top)
		if g.Role == sessiontemplate.MainRole && size != nil {
			return clusterGroups(out, *size)
		}
		groups = append(groups, out)
	}
	return groups, nil
}

// frontendsOf converts the ingress frontends of the template. The list is not nil.
func frontendsOf(list []sessiontemplate.IngressFrontend) ([]session.AppFrontendInput, error) {
	out := make([]session.AppFrontendInput, len(list))
	for i, f := range list {
		if f.GroupID == nil {
			return nil, invalid(fmt.Sprintf("the session template names a deleted ingress gateway group for app %s", f.AppName))
		}
		out[i] = session.AppFrontendInput{AppName: f.AppName, GroupID: *f.GroupID}
	}
	return out, nil
}

// startupOf is the startup command of the main group of the template.
func startupOf(t sessiontemplate.SessionTemplate) *string {
	for _, g := range t.KernelGroups {
		if g.Role == sessiontemplate.MainRole {
			return g.StartupCommand
		}
	}
	return nil
}

// clusterGroups is the main group of one replica and, for a size over 1, the sub group of the
// other replicas with the same settings.
func clusterGroups(main session.KernelGroupInput, size int32) ([]session.KernelGroupInput, error) {
	if size <= 0 {
		return nil, invalid(fmt.Sprintf("clusterSize %d is not positive", size))
	}
	one := int32(1)
	main.Role, main.ReplicaCount = session.MainRole, &one
	if size == 1 {
		return []session.KernelGroupInput{main}, nil
	}
	rest := size - 1
	sub := main
	sub.Role, sub.ReplicaCount = session.SubRole, &rest
	return []session.KernelGroupInput{main, sub}, nil
}

func groupInput(g sessiontemplate.KernelGroup) session.KernelGroupInput {
	replicas := g.ReplicaCount
	out := session.KernelGroupInput{
		Role: g.Role, ReplicaCount: &replicas, ImageID: g.ImageID, Shmem: g.Shmem, BootstrapScript: g.BootstrapScript,
	}
	for _, e := range g.Environ {
		out.Environ = append(out.Environ, session.EnvironInput{Key: e.Key, Value: e.Value})
	}
	for _, s := range g.ResourceSlots {
		out.Resources = append(out.Resources, session.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity})
	}
	for _, m := range g.Mounts {
		sub, dest := m.Subpath, m.MountDestination
		out.Mounts = append(out.Mounts, session.MountInput{VFolderID: m.VFolderID, Subpath: &sub, MountDestination: &dest, Permission: m.Permission})
	}
	return out
}

// override puts the values the request gives on the group.
func override(g, top session.KernelGroupInput) session.KernelGroupInput {
	if top.ImageID != nil {
		g.ImageID = top.ImageID
	}
	if top.DeviceModelID != nil {
		g.DeviceModelID = top.DeviceModelID
	}
	if len(top.Resources) > 0 {
		g.Resources = top.Resources
	}
	if top.Shmem != nil {
		g.Shmem = top.Shmem
	}
	if len(top.Environ) > 0 {
		g.Environ = top.Environ
	}
	if len(top.Mounts) > 0 {
		g.Mounts = top.Mounts
	}
	if len(top.PreopenPorts) > 0 {
		g.PreopenPorts = top.PreopenPorts
	}
	if top.BootstrapScript != nil {
		g.BootstrapScript = top.BootstrapScript
	}
	return g
}
