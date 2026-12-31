package recipeapi

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Starter settles what a create from a recipe makes. The store method documents the permission
// and the failures.
type Starter interface {
	Start(ctx context.Context, in recipe.StartInput) (recipe.Started, error)
}

// Request is the entity and the operation of a request that names a recipe, which its input
// errors carry.
type Request struct {
	Type entity.Type
	Op   errcode.Operation
}

// Inputs reads the input values of a recipe request: a JSON object by input name, or nothing.
func Inputs(of Request, raw []byte) (map[string]jsontext.Value, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var out map[string]jsontext.Value
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errcode.NewEntity(of.Type, of.Op, errcode.InvalidInput).
			WithMsg("recipe.inputs is an object from the name of an input to its value")
	}
	return out, nil
}

// WithRecipes returns the session Ops whose Create fills a request that names a recipe with the
// recipe (BEP-1106) before the create of ops, which checks and stores the result as that of any
// other request. The other operations are the ones of ops.
func WithRecipes(ops sessionapi.Ops, recipes Starter) sessionapi.Ops {
	return fromRecipes{Ops: ops, recipes: recipes}
}

type fromRecipes struct {
	sessionapi.Ops
	recipes Starter
}

// Create creates a session. A request that names a recipe is filled with the recipe first.
func (f fromRecipes) Create(ctx context.Context, in session.CreateInput) (session.Session, error) {
	if in.Recipe == nil {
		return f.Ops.Create(ctx, in)
	}
	start, err := sessionStart(in)
	if err != nil {
		return session.Session{}, err
	}
	started, err := f.recipes.Start(ctx, start)
	if err != nil {
		return session.Session{}, err
	}
	if in, err = startedSession(in, started); err != nil {
		return session.Session{}, err
	}
	return f.Ops.Create(ctx, in)
}

// sessionStart is what the recipe of a session create is settled from.
func sessionStart(in session.CreateInput) (recipe.StartInput, error) {
	var none recipe.StartInput
	if in.SessionTemplateID != nil {
		return none, sessionapi.InvalidInput(errcode.Create, "a request names a recipe or a session template, not both")
	}
	r := in.Recipe
	device, err := requestedDevice(in)
	if err != nil {
		return none, err
	}
	return recipe.StartInput{
		SuggestInput: recipe.SuggestInput{RecipeID: r.RecipeID, RevisionID: r.RevisionID, ProjectID: &in.ProjectID},
		Kind:         recipe.KindSession, Owner: in.UserID, ConfigurationID: r.ConfigurationID,
		DeviceModelID: device, ResourceGroupID: in.ResourceGroupID, Written: writtenSettings(in), Values: r.Inputs,
		// A list of the request, an empty one too, replaces that of the recipe.
		ListsFrontends: in.IngressFrontends != nil,
	}, nil
}

// requestedDevice is the device model the request names outside its kernel groups: that of the
// recipe or of the top level. recipe.StartInput.Device adds those of the kernel groups.
func requestedDevice(in session.CreateInput) (*devicemodelentity.DeviceModelID, error) {
	named := in.RecipeDeviceModelID
	if id := in.KernelGroup.DeviceModelID; id != nil {
		if named != nil && *named != *id {
			return nil, sessionapi.InvalidInput(errcode.Create, "the request names two device models")
		}
		named = id
	}
	return named, nil
}

// The values a recipe writes where a session create has its own.
const (
	recipeReadOnly  = "READ_ONLY"
	recipeReadWrite = "READ_WRITE"
	recipeSingle    = "SINGLE_NODE"
	recipeMulti     = "MULTI_NODE"
)

// writtenSettings is what the request writes, in the form of the settings of a recipe. The
// device model of the top level is left out: it narrows the combination.
func writtenSettings(in session.CreateInput) *recipe.SessionSettings {
	top := in.KernelGroup
	top.DeviceModelID = nil
	out := &recipe.SessionSettings{
		GroupValues: writtenGroup(top), ClusterSize: in.ClusterSize, Tier: in.Tier, Priority: in.Priority,
		IsPreemptible: in.IsPreemptible, Tag: in.Tag,
	}
	if in.Kind != nil {
		out.SessionType = new(strings.ToUpper(string(*in.Kind)))
	}
	if in.ClusterMode != nil {
		mode := recipeSingle
		if *in.ClusterMode == session.MultiNode {
			mode = recipeMulti
		}
		out.ClusterMode = &mode
	}
	if in.AgentSelectionPolicy != nil {
		out.AgentSelectionPolicy = new(strings.ToUpper(string(*in.AgentSelectionPolicy)))
	}
	if p := in.Interpolation; p != nil {
		out.Interpolation = &recipe.Interpolation{Delimiters: []recipe.Delimiter{}}
		for _, d := range p.Delimiters {
			out.Interpolation.Delimiters = append(out.Interpolation.Delimiters, recipe.Delimiter{Start: d.Start, End: d.End})
		}
	}
	if b := in.Batch; b != nil {
		out.Batch = &recipe.Batch{StartupCommand: &b.StartupCommand, TimeoutSec: b.TimeoutSec}
	}
	for _, g := range in.KernelGroups {
		out.KernelGroups = append(out.KernelGroups, recipe.KernelGroup{
			Role: g.Role, ReplicaCount: g.ReplicaCount, GroupValues: writtenGroup(g),
		})
	}
	return out
}

func writtenGroup(g session.KernelGroupInput) recipe.GroupValues {
	out := recipe.GroupValues{PreopenPorts: g.PreopenPorts, BootstrapScript: g.BootstrapScript}
	if g.ImageID != nil {
		out.ImageID = new(recipe.NewReference(g.ImageID.UUID()))
	}
	if g.DeviceModelID != nil {
		out.DeviceModelID = new(recipe.NewReference(g.DeviceModelID.UUID()))
	}
	// An empty list replaces that of the recipe.
	if g.Resources != nil {
		out.Resources = make([]recipe.Slot, 0, len(g.Resources))
	}
	for _, s := range g.Resources {
		out.Resources = append(out.Resources, recipe.Slot{SlotName: s.SlotName, Quantity: s.Quantity})
	}
	if g.Shmem != nil {
		out.Shmem = &recipe.Size{Expr: strconv.FormatInt(*g.Shmem, 10)}
	}
	for _, e := range g.Environ {
		out.Environ = append(out.Environ, recipe.Environ{Key: e.Key, Value: &e.Value})
	}
	for _, m := range g.Mounts {
		mount := recipe.Mount{
			VFolderID: new(recipe.NewReference(m.VFolderID.UUID())), Subpath: m.Subpath, MountDestination: m.MountDestination,
		}
		if m.Permission != nil {
			permission := recipeReadOnly
			if *m.Permission == "rw" {
				permission = recipeReadWrite
			}
			mount.MountPermission = &permission
		}
		out.Mounts = append(out.Mounts, mount)
	}
	return out
}

// startedSession is the create of the settled recipe: the values that differ from run to run are
// those of the request, every other one that of the settled settings.
func startedSession(in session.CreateInput, started recipe.Started) (session.CreateInput, error) {
	s, ok := started.Settings.(*recipe.SessionSettings)
	if !ok {
		return in, sessionapi.InvalidInput(errcode.Create, "the recipe is not of a session")
	}
	out := session.CreateInput{
		ProjectID: in.ProjectID, UserID: in.UserID, Name: in.Name, AgentIDs: in.AgentIDs, Dependencies: in.Dependencies,
		NetworkID: in.NetworkID, SessionGroupID: in.SessionGroupID, CallbackURL: in.CallbackURL, RunsImageCommand: in.RunsImageCommand,
		ResourceGroupID: &started.ResourceGroupID, Started: &started.Recipe, IngressFrontends: in.IngressFrontends,
		ClusterSize: s.ClusterSize, Tier: s.Tier, Priority: s.Priority, IsPreemptible: s.IsPreemptible, Tag: s.Tag,
	}
	if out.IngressFrontends == nil {
		out.IngressFrontends = startedFrontends(s)
	}
	if s.SessionType != nil {
		out.Kind = new(session.Kind(strings.ToLower(*s.SessionType)))
	}
	if s.ClusterMode != nil {
		mode := session.SingleNode
		if *s.ClusterMode == recipeMulti {
			mode = session.MultiNode
		}
		out.ClusterMode = &mode
	}
	if s.AgentSelectionPolicy != nil {
		out.AgentSelectionPolicy = new(session.AgentSelectionPolicy(strings.ToLower(*s.AgentSelectionPolicy)))
	}
	if p := s.Interpolation; p != nil {
		out.Interpolation = &session.Interpolation{}
		for _, d := range p.Delimiters {
			out.Interpolation.Delimiters = append(out.Interpolation.Delimiters, session.Delimiter{Start: d.Start, End: d.End})
		}
	}
	if b := s.Batch; b != nil {
		out.Batch = &session.BatchInput{TimeoutSec: b.TimeoutSec}
		if b.StartupCommand != nil {
			out.Batch.StartupCommand = *b.StartupCommand
		}
		if in.Batch != nil {
			out.Batch.StartsAt = in.Batch.StartsAt
		}
	}
	var err error
	if out.KernelGroup, err = startedGroup(s.GroupValues); err != nil {
		return in, err
	}
	for _, g := range s.KernelGroups {
		group, err := startedGroup(g.GroupValues)
		if err != nil {
			return in, err
		}
		group.Role, group.ReplicaCount = g.Role, g.ReplicaCount
		out.KernelGroups = append(out.KernelGroups, group)
	}
	return out, nil
}

// startedFrontends is the list of the recipe as a session create takes it, nil when not written.
func startedFrontends(s *recipe.SessionSettings) []session.AppFrontendInput {
	items := s.Frontends()
	if items == nil {
		return nil
	}
	out := make([]session.AppFrontendInput, len(items))
	for i, f := range items {
		out[i] = session.AppFrontendInput{AppName: f.AppName, GroupID: f.GroupID}
	}
	return out
}

// startedGroup is the kernel group of settled values, which hold no deleted reference.
func startedGroup(v recipe.GroupValues) (session.KernelGroupInput, error) {
	out := session.KernelGroupInput{PreopenPorts: v.PreopenPorts, BootstrapScript: v.BootstrapScript}
	if v.ImageID != nil {
		id, _ := v.ImageID.ID()
		out.ImageID = new(entity.NewID[entity.ImageKind](id))
	}
	if v.DeviceModelID != nil {
		id, _ := v.DeviceModelID.ID()
		out.DeviceModelID = new(entity.NewID[devicemodelentity.Kind](id))
	}
	for _, s := range v.Resources {
		out.Resources = append(out.Resources, session.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity})
	}
	if v.Shmem != nil {
		n, err := session.ParseSize(errcode.Create, v.Shmem.Expr)
		if err != nil {
			return out, err
		}
		out.Shmem = &n
	}
	for _, e := range v.Environ {
		// A variable with no value is one only an input would fill.
		if e.Value != nil {
			out.Environ = append(out.Environ, session.EnvironInput{Key: e.Key, Value: *e.Value})
		}
	}
	for _, m := range v.Mounts {
		id, _ := m.VFolderID.ID()
		mount := session.MountInput{VFolderID: entity.NewID[entity.VFolderKind](id), Subpath: m.Subpath, MountDestination: m.MountDestination}
		if m.MountPermission != nil {
			permission := session.DefaultMountPermission
			if *m.MountPermission == recipeReadWrite {
				permission = "rw"
			}
			mount.Permission = &permission
		}
		out.Mounts = append(out.Mounts, mount)
	}
	return out, nil
}
