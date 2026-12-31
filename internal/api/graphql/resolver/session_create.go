package resolver

import (
	"encoding/json/v2"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// sessionCreateInput converts the input of createSession. written is the input as the request
// wrote it.
func sessionCreateInput(in gen.CreateSessionInput, written writtenValue) (session.CreateInput, error) {
	out := session.CreateInput{
		ProjectID:         entity.NewID[entity.ProjectKind](in.ProjectID),
		Name:              in.Name,
		Tag:               in.Tag,
		CallbackURL:       in.CallbackURL,
		IsPreemptible:     in.IsPreemptible,
		RunsImageCommand:  in.RunsImageCommand,
		SessionTemplateID: in.SessionTemplateID,
		ClusterSize:       int32Ptr(in.ClusterSize),
		Tier:              int32Ptr(in.Tier),
		Priority:          int32Ptr(in.Priority),
		IngressFrontends:  sessionFrontends(in.IngressFrontends),
	}
	if in.UserID != nil {
		id := entity.NewID[entity.UserKind](*in.UserID)
		out.UserID = &id
	}
	if in.SessionType != nil {
		k := session.Kind(lower(string(*in.SessionType)))
		out.Kind = &k
	}
	if in.ClusterMode != nil {
		m := session.SingleNode
		if *in.ClusterMode == gen.ClusterModeMultiNode {
			m = session.MultiNode
		}
		out.ClusterMode = &m
	}
	if in.AgentSelectionPolicy != nil {
		p := session.AgentSelectionPolicy(lower(string(*in.AgentSelectionPolicy)))
		out.AgentSelectionPolicy = &p
	}
	if in.Interpolation != nil {
		out.Interpolation = &session.Interpolation{}
		for _, d := range in.Interpolation.Delimiters {
			out.Interpolation.Delimiters = append(out.Interpolation.Delimiters, session.Delimiter{Start: d.Start, End: d.End})
		}
	}
	if in.ResourceGroupID != nil {
		id := entity.NewID[entity.ResourceGroupKind](*in.ResourceGroupID)
		out.ResourceGroupID = &id
	}
	for _, id := range in.AgentIds {
		out.AgentIDs = append(out.AgentIDs, entity.NewID[entity.AgentKind](id))
	}
	out.Dependencies = sessionIDs(in.Dependencies)
	if in.NetworkID != nil {
		id := entity.NewID[entity.NetworkKind](*in.NetworkID)
		out.NetworkID = &id
	}
	if in.SessionGroupID != nil {
		id := entity.NewID[entity.SessionGroupKind](*in.SessionGroupID)
		out.SessionGroupID = &id
	}
	if b := in.Batch; b != nil {
		out.Batch = &session.BatchInput{StartupCommand: b.StartupCommand, StartsAt: b.StartsAt, TimeoutSec: int32Ptr(b.TimeoutSec)}
	}
	var err error
	if in.Recipe != nil {
		if out.Recipe, err = recipeRequest(*in.Recipe, written.field("recipe"), recipeapi.Request{Type: session.Type(), Op: errcode.Create}); err != nil {
			return out, err
		}
		if id := in.Recipe.DeviceModelID; id != nil {
			out.RecipeDeviceModelID = new(entity.NewID[devicemodelentity.Kind](*id))
		}
	}
	out.KernelGroup, err = kernelGroupInput(kernelGroupFields{
		Resources: in.Resources, Shmem: in.Shmem, Environ: in.Environ, Mounts: in.Mounts,
		Ports: in.PreopenPorts, Bootstrap: in.BootstrapScript, ImageID: in.ImageID, DeviceModelID: in.DeviceModelID,
	})
	if err != nil {
		return out, err
	}
	for _, g := range in.KernelGroups {
		kg, err := kernelGroupInput(kernelGroupFields{
			Role: g.Role, Replicas: g.ReplicaCount, ImageID: g.ImageID, DeviceModelID: g.DeviceModelID, Resources: g.Resources, Shmem: g.Shmem,
			Environ: g.Environ, Mounts: g.Mounts, Ports: g.PreopenPorts, Bootstrap: g.BootstrapScript,
		})
		if err != nil {
			return out, err
		}
		out.KernelGroups = append(out.KernelGroups, kg)
	}
	return out, nil
}

// sessionFrontends converts the ingress frontends of a create. A list left out stays nil, apart
// from an empty one.
func sessionFrontends(in []*gen.SessionIngressFrontendInput) []session.AppFrontendInput {
	if in == nil {
		return nil
	}
	out := make([]session.AppFrontendInput, len(in))
	for i, f := range in {
		out[i] = session.AppFrontendInput{
			AppName: f.AppName, GroupID: ingressGatewayGroupID(f.IngressGatewayGroupID),
			Subdomain: f.Subdomain, Port: f.Port,
		}
		if f.PortEnforcement != nil {
			out[i].Enforcement = session.PortEnforcement(lower(string(*f.PortEnforcement)))
		}
	}
	return out
}

// recipeRequest converts the recipe of a create.
func recipeRequest(in gen.RecipeStartInput, written writtenValue, of recipeapi.Request) (*recipeentity.Request, error) {
	out := &recipeentity.Request{RecipeID: entity.NewID[recipeentity.Kind](in.RecipeID)}
	if in.RevisionID != nil {
		out.RevisionID = new(entity.NewFieldID[recipeentity.RevisionKind](*in.RevisionID))
	}
	if in.ConfigurationID != nil {
		out.ConfigurationID = new(entity.NewFieldID[recipeentity.ConfigurationKind](*in.ConfigurationID))
	}
	if in.Inputs == nil {
		return out, nil
	}
	decoded, err := json.Marshal(in.Inputs)
	if err != nil {
		return nil, err
	}
	raw, err := written.field("inputs").json(decoded)
	if err != nil {
		return nil, err
	}
	out.Inputs, err = recipeapi.Inputs(of, raw)
	return out, err
}

// kernelGroupFields are the fields the top level of createSession and a kernel group of it
// share.
type kernelGroupFields struct {
	Role     string
	Replicas *int
	ImageID  *uuid.UUID
	// DeviceModelID is the requested device model.
	DeviceModelID *uuid.UUID
	Resources     []*gen.KernelGroupResourceSlotInput
	Shmem         *gen.BinarySizeInput
	Environ       []*gen.KernelGroupEnvironInput
	Mounts        []*gen.KernelGroupVFolderMountInput
	Ports         []int
	Bootstrap     *string
}

func kernelGroupInput(f kernelGroupFields) (session.KernelGroupInput, error) {
	out := session.KernelGroupInput{Role: f.Role, ReplicaCount: int32Ptr(f.Replicas), BootstrapScript: f.Bootstrap}
	if f.ImageID != nil {
		id := entity.NewID[entity.ImageKind](*f.ImageID)
		out.ImageID = &id
	}
	if f.DeviceModelID != nil {
		id := entity.NewID[devicemodelentity.Kind](*f.DeviceModelID)
		out.DeviceModelID = &id
	}
	// An empty list is kept apart from one left out: it replaces that of a recipe.
	if f.Resources != nil {
		out.Resources = make([]session.SlotInput, 0, len(f.Resources))
	}
	if f.Ports != nil {
		out.PreopenPorts = make([]int32, 0, len(f.Ports))
	}
	for _, r := range f.Resources {
		out.Resources = append(out.Resources, session.SlotInput{SlotName: r.SlotName, Quantity: string(r.Quantity)})
	}
	if f.Shmem != nil {
		n, err := session.ParseSize(errcode.Create, f.Shmem.Expr)
		if err != nil {
			return out, err
		}
		out.Shmem = &n
	}
	for _, e := range f.Environ {
		out.Environ = append(out.Environ, session.EnvironInput{Key: e.Key, Value: e.Value})
	}
	for _, m := range f.Mounts {
		perm, err := mountPermission(m.MountPermission)
		if err != nil {
			return out, err
		}
		out.Mounts = append(out.Mounts, session.MountInput{
			VFolderID: entity.NewID[entity.VFolderKind](m.VfolderID), Subpath: m.Subpath,
			MountDestination: m.MountDestination, Permission: perm,
		})
	}
	for _, p := range f.Ports {
		out.PreopenPorts = append(out.PreopenPorts, int32(p))
	}
	return out, nil
}

// mountPermission converts the mount permission of a request. NONE mounts nothing, so a
// request that asks it is refused.
func mountPermission(p *gen.VFolderMountPermission) (*string, error) {
	if p == nil {
		return nil, nil
	}
	var v string
	switch *p {
	case gen.VFolderMountPermissionReadOnly:
		v = "ro"
	case gen.VFolderMountPermissionReadWrite:
		v = "rw"
	case gen.VFolderMountPermissionNone:
		return nil, sessionapi.InvalidInput(errcode.Create, "a mount permission NONE mounts nothing")
	}
	return &v, nil
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

func lower(s string) string { return strings.ToLower(s) }
