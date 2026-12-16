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
// The kernel groups of the template are the groups of the session, and the top level kernel
// group values of the request (image, resources, shmem, environment, mounts, ports, bootstrap
// script) are put on the main group. A request with kernelGroups or clusterSize keeps its own
// groups or size, and the template gives no group.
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
	if len(in.KernelGroups) > 0 || in.ClusterSize != nil {
		return in, nil
	}
	groups, startup := groupsOf(t, in.KernelGroup)
	in.KernelGroups, in.KernelGroup = groups, session.KernelGroupInput{}
	if *in.Kind == session.KindBatch && in.Batch == nil {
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
// top level put on the main group. It returns the startup command of the main group.
func groupsOf(t sessiontemplate.SessionTemplate, top session.KernelGroupInput) ([]session.KernelGroupInput, *string) {
	groups := make([]session.KernelGroupInput, len(t.KernelGroups))
	var startup *string
	for i, g := range t.KernelGroups {
		out := session.KernelGroupInput{
			Role: g.Role, ReplicaCount: &g.ReplicaCount, ImageID: g.ImageID, Shmem: g.Shmem, BootstrapScript: g.BootstrapScript,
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
		if g.Role == sessiontemplate.MainRole {
			startup = g.StartupCommand
			out = override(out, top)
		}
		groups[i] = out
	}
	return groups, startup
}

// override puts the values the request gives on the group.
func override(g, top session.KernelGroupInput) session.KernelGroupInput {
	if top.ImageID != nil {
		g.ImageID = top.ImageID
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
