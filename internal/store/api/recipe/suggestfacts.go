package recipestore

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
)

// The scopes of a resource policy, as the queries name them.
const (
	scopeUser    = "user"
	scopeProject = "project"
	scopeDomain  = "domain"
)

// suggestFacts are what the suggestions are computed from, read with a number of statements
// that does not grow with the resource groups or the configurations.
type suggestFacts struct {
	target suggestTarget
	// unmerged are the configurations that are not merged, by name, with why; empty for one the
	// request does not name.
	unmerged map[string]string
	// allowedGroups are the ingress gateway groups of the lists of the configurations that the
	// domain and the project both allow.
	allowedGroups map[ingressgatewaygroupentity.IngressGatewayGroupID]bool
	// defaultRefusal is why a create with no list of ingress frontends cannot make one in the
	// default authenticated group, empty when it can or no configuration asks it.
	defaultRefusal string
	// unfillable are the required values no setting and no input gives, by configuration name.
	unfillable map[string][]string
	// gpuKernels and refused are those of recipe.SuggestResult, filled by request.
	gpuKernels map[recipe.Combination][]bool
	refused    *[]recipe.Refusal
	// configurations are those of the revision merged over the common settings, by name.
	configurations map[string]recipe.Effective
	groups         []*groupFacts
	// slotTypes are the enabled slots, requiredSlots those of them a session has to ask for.
	slotTypes     []string
	requiredSlots []string
	// placements is what is left of Options.MaxPlacements for the request.
	placements *int64
	// starts computes, for each combination to place, whether it starts now.
	starts map[recipe.Combination]func() bool
	// images are the images the caller can use: ready and readable, with their architecture.
	images map[uuid.UUID]string
	// servicePorts is the label of the service ports of those images.
	servicePorts map[uuid.UUID]string
	// inputs are those of the revision.
	inputs []recipe.Input
	// presets are the runtime variant presets of the settings and of the inputs, and variants
	// the runtime variants of the settings, by id.
	presets  map[uuid.UUID]sqlgen.ListSuggestionPresetVariantsRow
	variants map[uuid.UUID]sqlgen.ListSuggestionRuntimeVariantsRow
	// unreadableInputs are the inputs whose default folder the caller cannot read or the start
	// cannot mount.
	unreadableInputs []string
	profiles         map[entity.SessionProfileID]session.Profile
	policies         map[entity.ResourcePolicyID]policyFacts
}

// groupFacts are the facts of one resource group.
type groupFacts struct {
	id   entity.ResourceGroupID
	name string
	// isDefault puts the group before the others.
	isDefault bool
	// unit is the memory of one cuda.shares.
	unit int64
	// profileIDs are those of a session in the group, the first first.
	profileIDs []entity.SessionProfileID
	// free are the placeable agents with their free quantity, empty every agent with nothing on
	// it.
	free, empty []session.PlacementNode
	devices     []recipe.SuggestionDevice
	// allowed are the session types of the group.
	allowed []string
	// policies are those that bind a session in the group.
	policies []boundPolicy
	// used is the quantity of each slot the sessions of a scope occupy in the group.
	used map[string]map[string]*big.Rat
	// sessions is the number of sessions of a scope that hold resources in the group.
	sessions map[string]int64
}

// boundPolicy is a resource policy of a scope, of the whole scope or of its assignment to the
// group.
type boundPolicy struct {
	id       entity.ResourcePolicyID
	scope    string
	perGroup bool
}

// policyFacts are the total limits of a policy. A slot with a nil limit is not bounded.
type policyFacts struct {
	unlimited bool
	limits    map[string]*big.Rat
	// maxSessions and maxContainers are nil for no limit.
	maxSessions, maxContainers *int32
}

// suggestFacts reads the facts of the revision in the target. The configurations have what the
// request of the overlay of the target and its values write over them.
func (s *Store) suggestFacts(ctx context.Context, tx pgx.Tx, target suggestTarget, revision recipe.SavedRevision) (suggestFacts, error) {
	out := suggestFacts{
		target: target, inputs: revision.Inputs, configurations: map[string]recipe.Effective{}, placements: new(s.maxPlacements),
		starts:        map[recipe.Combination]func() bool{},
		allowedGroups: map[ingressgatewaygroupentity.IngressGatewayGroupID]bool{},
		unmerged:      map[string]string{}, unfillable: map[string][]string{}, gpuKernels: map[recipe.Combination][]bool{}, refused: new([]recipe.Refusal),
	}
	overlay := target.overlay
	overlay.Common, overlay.Inputs = revision.Common, revision.Inputs
	overlay.RevisionOnly = target.only != nil
	if err := overlay.CheckRequest(); err != nil {
		if target.start {
			err = errcode.During(err, target.operation)
		}
		return out, err
	}
	for _, c := range revision.Configurations {
		if target.chosen != nil && c.ID != *target.chosen {
			out.unmerged[c.Name] = ""
			continue
		}
		overlay.Configuration = c.Settings
		v, err := recipe.EffectiveSettings(overlay)
		if err != nil && !target.start {
			return out, err
		}
		// Merge as a start does for the chosen configuration (recipe.Settle), so that one it
		// cannot take is left out. A deleted reference excludes the configuration by itself.
		if err == nil && len(v.DeletedReferences) == 0 {
			var merged recipe.Merged
			merged, err = recipe.Merge(overlay)
			out.unfillable[c.Name] = merged.Unfillable
		}
		if err != nil {
			if target.chosen != nil {
				return out, errcode.During(err, target.operation)
			}
			out.unmerged[c.Name] = errcode.Reason(err)
			continue
		}
		out.configurations[c.Name] = v
	}
	owners, err := s.q.GetSuggestionOwners(ctx, tx, sqlgen.GetSuggestionOwnersParams{ProjectID: target.project, UserID: target.user})
	if err != nil {
		return out, err
	}
	// A deployment is checked by suggestTarget; a create takes a ready project only.
	if target.only == nil && owners.ProjectState != projectStateReady {
		return out, projectNotReady(target.kind)
	}
	if err := s.suggestIngressGroups(ctx, tx, &out, owners.DomainID); err != nil {
		return out, err
	}
	if out.groups, err = s.suggestGroups(ctx, tx, target, owners); err != nil {
		return out, err
	}
	slots, err := s.q.ListSuggestionSlotTypes(ctx, tx)
	if err != nil {
		return out, err
	}
	for _, v := range slots {
		out.slotTypes = append(out.slotTypes, v.SlotName)
		if v.Required {
			out.requiredSlots = append(out.requiredSlots, v.SlotName)
		}
	}
	if err := s.suggestNodes(ctx, tx, out.groups); err != nil {
		return out, err
	}
	if err := s.suggestLimits(ctx, tx, &out, owners); err != nil {
		return out, err
	}
	if err := s.suggestImages(ctx, tx, &out); err != nil {
		return out, err
	}
	if err := s.suggestPresetVariants(ctx, tx, &out); err != nil {
		return out, err
	}
	if err := s.suggestRuntimeVariants(ctx, tx, &out); err != nil {
		return out, err
	}
	out.unreadableInputs, err = s.unreadableInputs(ctx, tx, target.kind, revision.Inputs)
	return out, err
}

// readable are the ids of the given ones the acting user may read.
func (s *Store) readable(ctx context.Context, tx pgx.Tx, op rbac.BulkOp, ids []entity.RuntimeID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	d, err := s.gate.Bulk(ctx, tx, op, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range d.Allowed {
		out[id.UUID] = true
	}
	return out, nil
}

// suggestGroups lists the resource groups the workload may go to that the caller may read,
// with the profiles and the policies that hold in each.
func (s *Store) suggestGroups(ctx context.Context, tx pgx.Tx, target suggestTarget, owners sqlgen.GetSuggestionOwnersRow) ([]*groupFacts, error) {
	params := sqlgen.ListSuggestionGroupsParams{ProjectID: target.project, DomainID: owners.DomainID, UserID: target.user.UUID()}
	if target.only != nil {
		params.OnlyGroup = uuid.NullUUID{UUID: target.only.UUID(), Valid: true}
	}
	rows, err := s.q.ListSuggestionGroups(ctx, tx, params)
	if err != nil {
		return nil, err
	}
	ids := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID.Runtime()
	}
	readable, err := s.readable(ctx, tx, resourcegroup.BulkGetOperation(), ids)
	if err != nil {
		return nil, err
	}
	var groupIDs []uuid.UUID
	for _, r := range rows {
		if readable[r.ID.UUID()] {
			groupIDs = append(groupIDs, r.ID.UUID())
		}
	}
	assigned, err := s.q.ListSuggestionAssignments(ctx, tx, sqlgen.ListSuggestionAssignmentsParams{
		ProjectID: target.project, UserID: target.user, DomainID: owners.DomainID, GroupIds: groupIDs,
	})
	if err != nil {
		return nil, err
	}
	type key struct {
		group entity.ResourceGroupID
		scope string
	}
	assignments := map[key]sqlgen.ListSuggestionAssignmentsRow{}
	for _, a := range assigned {
		assignments[key{a.ResourceGroupID, a.Scope}] = a
	}
	// The order of the profiles of a session create: the project, the user, the domain, then the
	// resource group. The profile of the assignment replaces the own one.
	scopes := []struct {
		name    string
		profile *entity.SessionProfileID
		policy  *entity.ResourcePolicyID
	}{
		{scopeProject, owners.ProjectProfileID, owners.ProjectPolicyID},
		{scopeUser, owners.UserProfileID, &owners.UserPolicyID},
		{scopeDomain, owners.DomainProfileID, owners.DomainPolicyID},
	}
	var out []*groupFacts
	for _, r := range rows {
		if !readable[r.ID.UUID()] {
			continue
		}
		// Every replica of a deployment is an inference session, and it stays in its group.
		if target.only != nil && !session.AllowsKind(r.AllowedSessionTypes, session.KindInference) {
			return nil, errcode.NewEntity(deployment.Type(), errcode.Read, errcode.InvalidInput).
				WithMsg(session.KindRefusal(session.KindInference))
		}
		g := &groupFacts{
			id: r.ID, name: r.Name, isDefault: r.IsDefault, unit: session.DefaultCudaShareUnitMemory, allowed: r.AllowedSessionTypes,
			used: map[string]map[string]*big.Rat{}, sessions: map[string]int64{},
		}
		if r.CudaShareUnitMemory.Valid {
			g.unit = r.CudaShareUnitMemory.Int64
		}
		for _, sc := range scopes {
			a := assignments[key{r.ID, sc.name}]
			switch {
			case a.SessionProfileID != nil:
				g.profileIDs = append(g.profileIDs, *a.SessionProfileID)
			case sc.profile != nil:
				g.profileIDs = append(g.profileIDs, *sc.profile)
			}
			if sc.policy != nil {
				g.policies = append(g.policies, boundPolicy{id: *sc.policy, scope: sc.name})
			}
			if a.ResourcePolicyID != nil {
				g.policies = append(g.policies, boundPolicy{id: *a.ResourcePolicyID, scope: sc.name, perGroup: true})
			}
		}
		if r.SessionProfileID != nil {
			g.profileIDs = append(g.profileIDs, *r.SessionProfileID)
		}
		out = append(out, g)
	}
	return out, nil
}

// suggestNodes reads the agents of the groups, their resources and devices.
func (s *Store) suggestNodes(ctx context.Context, tx pgx.Tx, groups []*groupFacts) error {
	groupIDs := make([]uuid.UUID, len(groups))
	byGroup := map[entity.ResourceGroupID]*groupFacts{}
	for i, g := range groups {
		groupIDs[i], byGroup[g.id] = g.id.UUID(), g
	}
	agents, err := s.q.ListSuggestionAgents(ctx, tx, groupIDs)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(agents))
	agentIDs := make([]entity.AgentID, len(agents))
	for i, a := range agents {
		ids[i], agentIDs[i] = a.ID.UUID(), a.ID
	}
	resources, err := s.q.ListSuggestionAgentResources(ctx, tx, ids)
	if err != nil {
		return err
	}
	devices, err := s.devices.Agents(ctx, tx, agentIDs)
	if err != nil {
		return err
	}
	var models []uuid.UUID
	for _, a := range devices {
		for _, d := range a.Devices {
			if d.Model != uuid.Nil && !slices.Contains(models, d.Model) {
				models = append(models, d.Model)
			}
		}
	}
	rows, err := s.q.ListSuggestionDeviceModels(ctx, tx, models)
	if err != nil {
		return err
	}
	names := map[uuid.UUID]string{}
	for _, r := range rows {
		names[r.ID.UUID()] = r.DisplayName
	}
	free, capacity := map[entity.AgentID]session.Quantities{}, map[entity.AgentID]session.Quantities{}
	for _, a := range agents {
		free[a.ID], capacity[a.ID] = session.Quantities{}, session.Quantities{}
	}
	for _, r := range resources {
		f, err := number(r.Free)
		if err != nil {
			return err
		}
		c, err := number(r.Capacity)
		if err != nil {
			return err
		}
		free[r.AgentID][r.SlotName], capacity[r.AgentID][r.SlotName] = f, c
	}
	memory := map[entity.ResourceGroupID]map[uuid.UUID]int64{}
	for i, a := range agents {
		g := byGroup[a.ResourceGroupID]
		node := session.PlacementNode{ID: a.ID.UUID(), Architecture: a.Architecture, Free: free[a.ID]}
		bare := session.PlacementNode{ID: a.ID.UUID(), Architecture: a.Architecture, Free: capacity[a.ID]}
		// The devices are in the order of the agent ids, as the agents are.
		if d := devices[i]; len(d.Devices) > 0 {
			node.GPU, bare.GPU = newNodeGPU(d, true), newNodeGPU(d, false)
			if memory[g.id] == nil {
				memory[g.id] = map[uuid.UUID]int64{}
			}
			for _, v := range d.Devices {
				n := new(big.Int).Quo(v.Memory.Num(), v.Memory.Denom()).Int64()
				memory[g.id][v.Model] = max(memory[g.id][v.Model], n)
			}
		}
		// A request is over a node when no node of the group holds it, powered or not.
		g.empty = append(g.empty, bare)
		if a.Placeable {
			g.free = append(g.free, node)
		}
	}
	for _, g := range groups {
		for _, id := range slices.SortedFunc(maps.Keys(memory[g.id]), compareUUID) {
			g.devices = append(g.devices, recipe.SuggestionDevice{
				ModelID: entity.NewID[devicemodelentity.Kind](id), Name: names[id], Memory: memory[g.id][id],
			})
		}
	}
	return nil
}

// suggestLimits reads the session profiles, the policies and the occupied quantities.
func (s *Store) suggestLimits(ctx context.Context, tx pgx.Tx, out *suggestFacts, owners sqlgen.GetSuggestionOwnersRow) error {
	var profileIDs, policyIDs []uuid.UUID
	for _, g := range out.groups {
		for _, id := range g.profileIDs {
			profileIDs = append(profileIDs, id.UUID())
		}
		for _, p := range g.policies {
			policyIDs = append(policyIDs, p.id.UUID())
		}
	}
	profiles, err := s.q.ListSuggestionProfiles(ctx, tx, profileIDs)
	if err != nil {
		return err
	}
	slots, err := s.q.ListSuggestionProfileSlots(ctx, tx, profileIDs)
	if err != nil {
		return err
	}
	out.profiles = map[entity.SessionProfileID]session.Profile{}
	for _, r := range profiles {
		p := session.Profile{ImageID: r.KernelImageID}
		if r.KernelSharedMemory.Valid {
			p.Shmem = &r.KernelSharedMemory.Int64
		}
		if r.ClusterMode.Valid {
			p.ClusterMode = new(session.ClusterMode(r.ClusterMode.String))
		}
		out.profiles[r.ID] = p
	}
	for _, r := range slots {
		p := out.profiles[r.SessionProfileID]
		p.Slots = append(p.Slots, session.SlotInput{SlotName: r.SlotName, Quantity: r.Quantity})
		out.profiles[r.SessionProfileID] = p
	}
	limits, err := s.q.ListSuggestionPolicyLimits(ctx, tx, policyIDs)
	if err != nil {
		return err
	}
	out.policies = map[entity.ResourcePolicyID]policyFacts{}
	for _, r := range limits {
		p, ok := out.policies[r.PolicyID]
		if !ok {
			p = policyFacts{unlimited: r.DefaultForUnspecified == defaultUnlimited, limits: map[string]*big.Rat{}}
			if r.MaxConcurrentSessions.Valid {
				p.maxSessions = &r.MaxConcurrentSessions.Int32
			}
			if r.MaxContainersPerSession.Valid {
				p.maxContainers = &r.MaxContainersPerSession.Int32
			}
		}
		if r.SlotName != "" {
			p.limits[r.SlotName] = nil
			if r.Limited {
				if p.limits[r.SlotName], err = number(r.Quantity); err != nil {
					return err
				}
			}
		}
		out.policies[r.PolicyID] = p
	}
	return s.suggestOccupied(ctx, tx, out, owners.DomainID)
}

// defaultUnlimited is the value of default_for_unspecified that leaves a slot with no limit.
const defaultUnlimited = "UNLIMITED"

func (s *Store) suggestOccupied(ctx context.Context, tx pgx.Tx, out *suggestFacts, domain entity.DomainID) error {
	states := session.HoldingStates()
	holding := make([]string, len(states))
	for i, st := range states {
		holding[i] = string(st)
	}
	rows, err := s.q.ListSuggestionOccupied(ctx, tx, sqlgen.ListSuggestionOccupiedParams{
		UserID: &out.target.user, ProjectID: out.target.project, DomainID: domain, Holding: holding,
	})
	if err != nil {
		return err
	}
	replicas, err := s.suggestReplicas(ctx, tx, replicaOwners{user: out.target.user, project: out.target.project, domain: domain})
	if err != nil {
		return err
	}
	rows = append(rows, replicas.occupied...)
	// The quantities of the whole scope are kept under the empty group key.
	whole := map[string]map[string]*big.Rat{}
	byGroup := map[entity.ResourceGroupID]*groupFacts{}
	for _, g := range out.groups {
		byGroup[g.id] = g
	}
	add := func(into map[string]map[string]*big.Rat, scope, slot string, q *big.Rat) {
		if into[scope] == nil {
			into[scope] = map[string]*big.Rat{}
		}
		sum := new(big.Rat).Set(q)
		if old := into[scope][slot]; old != nil {
			sum.Add(sum, old)
		}
		into[scope][slot] = sum
	}
	for _, r := range rows {
		q, err := number(r.Quantity)
		if err != nil {
			return err
		}
		add(whole, r.Scope, r.SlotName, q)
		if g, ok := byGroup[r.ResourceGroupID]; ok {
			add(g.used, r.Scope, r.SlotName, q)
		}
	}
	counts, err := s.q.ListSuggestionSessionCounts(ctx, tx, sqlgen.ListSuggestionSessionCountsParams{
		UserID: &out.target.user, ProjectID: out.target.project, DomainID: domain, Holding: holding,
	})
	if err != nil {
		return err
	}
	for _, r := range append(counts, replicas.counts...) {
		for _, g := range out.groups {
			g.sessions[wholeScope+r.Scope] += r.Sessions
			if g.id == r.ResourceGroupID {
				g.sessions[r.Scope] += r.Sessions
			}
		}
	}
	for _, g := range out.groups {
		for scope, slots := range whole {
			for slot, q := range slots {
				add(g.used, wholeScope+scope, slot, q)
			}
		}
	}
	return nil
}

// wholeScope marks the used quantities of a scope in every resource group.
const wholeScope = "whole "

// suggestImages reads which images of the settings and the profiles the caller can use.
func (s *Store) suggestImages(ctx context.Context, tx pgx.Tx, out *suggestFacts) error {
	var ids []uuid.UUID
	add := func(id uuid.UUID) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, c := range out.configurations {
		for _, r := range recipe.References(c.Settings, recipe.ReferenceImage) {
			add(r)
		}
	}
	for _, p := range out.profiles {
		if p.ImageID != nil {
			add(p.ImageID.UUID())
		}
	}
	rows, err := s.q.ListSuggestionImages(ctx, tx, sqlgen.ListSuggestionImagesParams{Label: image.LabelServicePorts, Ids: ids})
	if err != nil {
		return err
	}
	ends := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		ends[i] = r.ID.Runtime()
	}
	readable, err := s.readable(ctx, tx, image.BulkGetOperation(), ends)
	if err != nil {
		return err
	}
	out.images, out.servicePorts = map[uuid.UUID]string{}, map[uuid.UUID]string{}
	for _, r := range rows {
		if r.State == imageReady && readable[r.ID.UUID()] {
			out.images[r.ID.UUID()], out.servicePorts[r.ID.UUID()] = r.Architecture, r.ServicePorts
		}
	}
	return nil
}

// imageReady is the state of an image a create takes.
const imageReady = "ready"

// suggestIngressGroups reads which ingress gateway groups of the lists of the configurations the
// create allows, one statement for each group.
func (s *Store) suggestIngressGroups(ctx context.Context, tx pgx.Tx, out *suggestFacts, domain entity.DomainID) error {
	// A request that lists its frontends makes none in the default group.
	defaults := false
	var groups []ingressgatewaygroupentity.IngressGatewayGroupID
	for _, c := range out.configurations {
		var values recipe.DeploymentValues
		switch v := c.Settings.(type) {
		case *recipe.SessionSettings:
			for _, f := range v.Frontends() {
				groups = append(groups, f.GroupID)
			}
		case *recipe.DeploymentSettings:
			values = v.DeploymentValues
			defaults = defaults || values.IngressFrontends == nil
		case *recipe.ModelDeploymentSettings:
			values = v.DeploymentValues
			defaults = defaults || values.IngressFrontends == nil
		}
		for _, f := range values.Frontends() {
			groups = append(groups, f.GroupID)
		}
	}
	for _, group := range groups {
		if _, ok := out.allowedGroups[group]; ok {
			continue
		}
		allowed, err := ingressclaim.GroupAllowed(ctx, tx, ingressclaim.Use{
			Group: group.Runtime(), Domain: domain.UUID(), Project: out.target.project.UUID(),
		})
		if err != nil {
			return err
		}
		out.allowedGroups[group] = allowed
	}
	if !defaults || out.target.overlay.ListsFrontends || out.target.only != nil {
		return nil
	}
	return s.suggestDefaultGroup(ctx, tx, out, domain)
}

// suggestDefaultGroup reads whether the create can make the frontend of a list not written
// (createFrontend of the deployment store).
func (s *Store) suggestDefaultGroup(ctx context.Context, tx pgx.Tx, out *suggestFacts, domain entity.DomainID) error {
	id, found, err := ingressuse.Current(ctx, tx, string(ingressgatewaygroup.PurposeAuthenticated))
	if err != nil {
		return err
	}
	if !found {
		out.defaultRefusal = "there is no default ingress gateway group"
		return nil
	}
	allowed, err := ingressclaim.GroupAllowed(ctx, tx, ingressclaim.Use{
		Group:  entity.RuntimeID{Type: ingressgatewaygroup.Type(), UUID: id},
		Domain: domain.UUID(), Project: out.target.project.UUID(),
	})
	if err != nil {
		return err
	}
	if !allowed {
		out.defaultRefusal = "the domain and the project do not both allow the default ingress gateway group"
	}
	return nil
}

// suggestPresetVariants reads the runtime variants of the runtime variant presets.
func (s *Store) suggestPresetVariants(ctx context.Context, tx pgx.Tx, out *suggestFacts) error {
	var ids []uuid.UUID
	for _, c := range out.configurations {
		ids = append(ids, recipe.References(c.Settings, recipe.ReferenceRuntimeVariantPreset)...)
	}
	for _, in := range out.inputs {
		if p := in.Target.RuntimeVariantPresetID; p != nil {
			if id, ok := p.ID(); ok {
				ids = append(ids, id)
			}
		}
	}
	out.presets = map[uuid.UUID]sqlgen.ListSuggestionPresetVariantsRow{}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.ListSuggestionPresetVariants(ctx, tx, ids)
	for _, r := range rows {
		out.presets[r.ID.UUID()] = r
	}
	return err
}

// suggestRuntimeVariants reads the runtime variants of the settings.
func (s *Store) suggestRuntimeVariants(ctx context.Context, tx pgx.Tx, out *suggestFacts) error {
	var ids []uuid.UUID
	for _, c := range out.configurations {
		ids = append(ids, recipe.References(c.Settings, recipe.ReferenceRuntimeVariant)...)
	}
	out.variants = map[uuid.UUID]sqlgen.ListSuggestionRuntimeVariantsRow{}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.ListSuggestionRuntimeVariants(ctx, tx, ids)
	for _, r := range rows {
		out.variants[r.ID.UUID()] = r
	}
	return err
}

// mountable reports whether the create of the kind mounts a folder of the state: that of a
// session takes each one that is not in the trash or being purged, that of a deployment a ready
// one.
func mountable(kind recipe.Kind, state lifecycle.State) bool {
	if kind == recipe.KindSession {
		return state != lifecycle.StateDeleted && state != lifecycle.StatePurging
	}
	return state == lifecycle.StateReady
}

// unreadableInputs names the inputs whose default folder the caller cannot read or the create
// of the kind cannot mount.
func (s *Store) unreadableInputs(ctx context.Context, tx pgx.Tx, kind recipe.Kind, inputs []recipe.Input) ([]string, error) {
	folders := map[uuid.UUID][]string{}
	var ids []uuid.UUID
	var ends []entity.RuntimeID
	for _, in := range inputs {
		if in.DefaultVFolderID == nil {
			continue
		}
		if id, ok := in.DefaultVFolderID.ID(); ok {
			if folders[id] == nil {
				ids = append(ids, id)
				ends = append(ends, entity.NewID[entity.VFolderKind](id).Runtime())
			}
			folders[id] = append(folders[id], in.Name)
		}
	}
	readable, err := s.readable(ctx, tx, vfolder.BulkGetOperation(), ends)
	if err != nil {
		return nil, err
	}
	var rows []sqlgen.ListSuggestionVFoldersRow
	if len(ids) > 0 {
		if rows, err = s.q.ListSuggestionVFolders(ctx, tx, ids); err != nil {
			return nil, err
		}
	}
	usable := map[uuid.UUID]bool{}
	for _, r := range rows {
		usable[r.ID.UUID()] = mountable(kind, lifecycle.State(r.State))
	}
	var out []string
	for id, names := range folders {
		if !readable[id] || !usable[id] {
			out = append(out, names...)
		}
	}
	slices.Sort(out)
	return out, nil
}

func compareUUID(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }

func number(v string) (*big.Rat, error) {
	q, ok := new(big.Rat).SetString(v)
	if !ok {
		return nil, fmt.Errorf("%q is not a decimal number", v)
	}
	return q, nil
}

// nodeGPU places the GPU of kernels on the devices of an agent with the rule of the placement of
// the worker (domain/gpufit). Only Place is used: a suggestion tells no shortfall.
type nodeGPU struct{ node gpufit.Node }

func newNodeGPU(a devicecount.Agent, held bool) nodeGPU {
	devices := make([]gpufit.Device, len(a.Devices))
	for i, d := range a.Devices {
		devices[i] = gpufit.Device(d)
	}
	var holds []gpufit.Hold
	if held {
		for _, h := range a.Holds {
			holds = append(holds, gpufit.Hold(h))
		}
	}
	return nodeGPU{node: gpufit.NewNode(a.ID, devices, holds)}
}

func (g nodeGPU) Place(kernels []session.FitKernel, freeMemory *big.Rat) (session.GPUPlaced, bool) {
	requests := make([]gpufit.Request, len(kernels))
	for i, k := range kernels {
		requests[i] = gpufit.Request{Model: k.DeviceModelID, Devices: k.Devices, Memory: new(big.Rat)}
		if mem := k.Demand[session.SlotCudaMem]; k.Devices == 0 && mem != nil {
			requests[i].Memory = mem
		}
	}
	placed, ok := gpufit.Place(g.node, requests)
	if !ok || !placed.Within(freeMemory) {
		return session.GPUPlaced{}, false
	}
	return session.GPUPlaced{Memory: placed.Memory, Left: nodeGPU{node: placed.Left}}, true
}

func (nodeGPU) Lack(*devicemodelentity.DeviceModelID, []session.FitKernel) session.GPULack {
	return session.GPULack{}
}

func (nodeGPU) Models() []*devicemodelentity.DeviceModelID { return nil }
