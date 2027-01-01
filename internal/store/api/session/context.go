package sessionstore

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/vfoldermount"
)

// scheduling defaults of a resource group that has no scheduling profile: the column defaults
// of scheduling_profiles.
const (
	defaultTier     int32 = 10
	defaultPriority int32 = 0
)

// created is what a create settled from the request and the rows it reads: the plan and the
// values the rows of the plan refer to.
type created struct {
	plan        session.Plan
	userID      entity.UserID
	userRole    string
	domainID    entity.DomainID
	hostNetwork bool
	// networkDriver is the default network driver of the resource group. Empty makes no network.
	networkDriver string
	projectID     entity.ProjectID
	resourceGroup entity.ResourceGroupID
	handler       []byte
	network       *entity.NetworkID
	networkType   session.NetworkType
	// ownsNetwork is true for a volatile session of more than one kernel: the create makes the
	// network of the session.
	ownsNetwork bool
	slotTypes   map[string]entity.ResourceSlotTypeID
	images      map[entity.ImageID]sqlgen.GetCreateImageRow
	// assigns and own are the resource group assignments and the own resource policies of the
	// three owners, which the policy check reads.
	assigns groupAssignments
	own     ownPolicies
}

// settle reads what the request refers to and settles the plan: the project, the user, the
// resource group, the profiles and policies, the images, the slots and the other references.
func (s *Store) settle(ctx context.Context, tx pgx.Tx, in session.CreateInput, user entity.UserID) (created, error) {
	c, err := s.resolve(ctx, tx, resolveSpec{in: in, user: user, checkName: true})
	if err != nil {
		return c, err
	}
	return c, s.settleRefs(ctx, tx, in, &c)
}

// resolve settles the plan of the request and what the plan refers to: the project, the user, the
// resource group, the profiles, the images and the slots. A compute schedule resolves a request
// the way a create does, and leaves the name unchecked (checkName false) and the policies unread.
func (s *Store) resolve(ctx context.Context, tx pgx.Tx, spec resolveSpec) (created, error) {
	in, user, checkName := spec.in, spec.user, spec.checkName
	op := errcode.Create
	bad := func(msg string) error {
		return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	c := created{userID: user, projectID: in.ProjectID}
	project, err := s.q.GetCreateProject(ctx, tx, in.ProjectID)
	if err != nil {
		return c, db.TranslateError(err, entity.ProjectKind{}.Type(), op)
	}
	if project.State != "ready" {
		return c, bad("the project is not ready")
	}
	owner, err := s.q.GetCreateUser(ctx, tx, user)
	if err != nil {
		return c, db.TranslateError(err, entity.UserKind{}.Type(), op)
	}
	if owner.State != "ready" || owner.DomainID != project.DomainID {
		return c, bad("the user is not a ready user of the domain of the project")
	}
	c.userRole = owner.Role
	domain, err := s.q.GetCreateDomain(ctx, tx, project.DomainID)
	if err != nil {
		return c, db.TranslateError(err, entity.DomainKind{}.Type(), op)
	}

	c.domainID = project.DomainID
	rgID, err := s.resourceGroup(ctx, tx, in, c)
	if err != nil {
		return c, err
	}
	c.resourceGroup = rgID
	rg, err := s.q.GetCreateResourceGroup(ctx, tx, rgID)
	if err != nil {
		return c, db.TranslateError(err, entity.ResourceGroupKind{}.Type(), op)
	}
	kind := session.KindInteractive
	if in.Kind != nil {
		kind = *in.Kind
	}
	if !session.AllowsKind(rg.AllowedSessionTypes, kind) {
		return c, bad(session.KindRefusal(kind))
	}

	assigns, err := s.assignments(ctx, tx, c)
	if err != nil {
		return c, err
	}
	personal := session.Profile{SupplementaryGIDs: owner.ContainerGids}
	if owner.ContainerUid.Valid {
		personal.UID = &owner.ContainerUid.Int32
	}
	if owner.ContainerMainGid.Valid {
		personal.MainGID = &owner.ContainerMainGid.Int32
	}
	profiles, err := s.profiles(ctx, tx, []*entity.SessionProfileID{
		targetProfile(assigns.profiles.project, project.SessionProfileID), targetProfile(assigns.profiles.user, owner.SessionProfileID),
		targetProfile(assigns.profiles.domain, domain.SessionProfileID), rg.SessionProfileID,
	}, personal)
	if err != nil {
		return c, err
	}
	defaults := groupDefaults(rg)
	c.hostNetwork = rg.UseHostNetwork
	c.networkDriver = rg.NetworkDriver.String
	c.handler = rg.HandlerOptions
	if len(c.handler) == 0 {
		c.handler = []byte("{}")
	}
	generated, err := uuid.NewV7()
	if err != nil {
		return c, err
	}
	c.plan, err = in.Resolve(defaults, profiles, generated.String())
	if err != nil {
		return c, err
	}
	if checkName {
		if _, found, err := db.Optional(s.q.LookupUnfinishedSessionName(ctx, tx, sqlgen.LookupUnfinishedSessionNameParams{UserID: &user, Name: c.plan.Name})); err != nil {
			return c, db.TranslateError(err, session.Type(), op)
		} else if found {
			return c, session.NameConflict(op)
		}
	}
	if err := s.settleSlots(ctx, tx, &c); err != nil {
		return c, err
	}
	if err := s.settleImages(ctx, tx, &c); err != nil {
		return c, err
	}
	c.assigns = assigns
	c.own = ownPolicies{user: owner.ResourcePolicyID, project: project.ResourcePolicyID, domain: domain.ResourcePolicyID}
	return c, nil
}

// resolveSpec is what resolve settles: the request, the user the session belongs to, and whether
// a name already used by an unfinished session of the user is a conflict.
type resolveSpec struct {
	in        session.CreateInput
	user      entity.UserID
	checkName bool
}

type ownPolicies struct {
	user            entity.ResourcePolicyID
	project, domain *entity.ResourcePolicyID
}

// lockDeviceModels locks the device models of the kernel groups in the order of their ids, as a
// merge locks them, so that the two do not deadlock. The inserts of the groups would lock them in
// the order of the groups. A device model that does not exist is refused by checkDeviceModels.
func (s *Store) lockDeviceModels(ctx context.Context, tx pgx.Tx, c created) error {
	models := requestedDeviceModels(c)
	if len(models) == 0 {
		return nil
	}
	return db.TranslateError(s.q.LockDeviceModels(ctx, tx, models), session.Type(), errcode.Create)
}

// requestedDeviceModels is the device models the kernel groups name, each once.
func requestedDeviceModels(c created) []uuid.UUID {
	var models []uuid.UUID
	for _, g := range c.plan.Groups {
		if g.DeviceModelID != nil {
			models = append(models, g.DeviceModelID.UUID())
		}
	}
	return uniqueUUIDs(models)
}

// checkDeviceModels refuses a device model that no device of an agent of the resource group has.
func (s *Store) checkDeviceModels(ctx context.Context, tx pgx.Tx, c created) error {
	models := requestedDeviceModels(c)
	if len(models) == 0 {
		return nil
	}
	n, err := s.q.CountDeviceModelsOfResourceGroup(ctx, tx, sqlgen.CountDeviceModelsOfResourceGroupParams{ResourceGroupID: c.resourceGroup, Ids: models})
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Create)
	}
	if int(n) != len(models) {
		return errcode.NewEntity(session.Type(), errcode.Create, errcode.InvalidInput).WithMsg("a device model is not of a device of the resource group")
	}
	return nil
}

// settleRefs reads the policies and the references of the settled plan.
func (s *Store) settleRefs(ctx context.Context, tx pgx.Tx, in session.CreateInput, c *created) error {
	if err := s.checkPolicies(ctx, tx, *c, c.refs(c.own, c.assigns)); err != nil {
		return err
	}
	if err := s.settleReferences(ctx, tx, in, c); err != nil {
		return err
	}
	if err := s.checkProfileReferences(ctx, tx, in, *c); err != nil {
		return err
	}
	return s.checkMounts(ctx, tx, *c)
}

// groupDefaults are the defaults of a session in the resource group: those of its scheduling
// profile, or the built-in ones.
func groupDefaults(rg sqlgen.GetCreateResourceGroupRow) session.Defaults {
	if !rg.DefaultTier.Valid {
		return session.Defaults{Tier: defaultTier, Priority: defaultPriority, IsPreemptible: true, AgentSelectionPolicy: session.AgentPreferred}
	}
	return session.Defaults{
		Tier: rg.DefaultTier.Int32, Priority: rg.DefaultPriority.Int32, IsPreemptible: rg.DefaultIsPreemptible.Bool,
		AgentSelectionPolicy: session.AgentSelectionPolicy(rg.DefaultAgentSelectionPolicy.String),
		CudaShareUnitMemory:  rg.CudaShareUnitMemory.Int64,
	}
}

// resourceGroup is the resource group of the session: the one the request names, which the
// project and the domain may both use and the user is a member of the project, or the first such one.
func (s *Store) resourceGroup(ctx context.Context, tx pgx.Tx, in session.CreateInput, c created) (entity.ResourceGroupID, error) {
	op := errcode.Create
	if in.ResourceGroupID != nil {
		ok, err := s.q.IsResourceGroupUsable(ctx, tx, sqlgen.IsResourceGroupUsableParams{
			ProjectID: in.ProjectID, ResourceGroupID: *in.ResourceGroupID, DomainID: c.domainID, UserID: c.userID.UUID(),
		})
		if err != nil {
			return entity.ResourceGroupID{}, db.TranslateError(err, session.Type(), op)
		}
		if !ok.Valid || !ok.Bool {
			return entity.ResourceGroupID{}, errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg("the resource group is not usable")
		}
		return *in.ResourceGroupID, nil
	}
	ids, err := s.q.ListUsableResourceGroups(ctx, tx, sqlgen.ListUsableResourceGroupsParams{ProjectID: in.ProjectID, DomainID: c.domainID, UserID: c.userID.UUID()})
	if err != nil {
		return entity.ResourceGroupID{}, db.TranslateError(err, session.Type(), op)
	}
	if len(ids) == 0 {
		return entity.ResourceGroupID{}, errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg("no resource group is usable")
	}
	return ids[0], nil
}

// assigned are the profile (or policy) of the resource group assignment of each owner.
type assigned[T any] struct{ project, user, domain *T }

// groupAssignments are the profiles and policies the resource group assigns to the project,
// the user and the domain.
type groupAssignments struct {
	profiles assigned[entity.SessionProfileID]
	policies policySet
}

type policySet struct{ project, user, domain *entity.ResourcePolicyID }

// policyRef is a place a resource policy is read from: the policy of an owner counts the
// pending sessions of the owner in every resource group, and the policy of the assignment of the
// resource group only those in that group.
type policyRef struct {
	id    entity.ResourcePolicyID
	user  *entity.UserID
	proj  *entity.ProjectID
	dom   *entity.DomainID
	group *entity.ResourceGroupID
}

// refs lists the places of the policies of the three owners: the own policy of each and the
// policy of its assignment of the resource group.
func (c created) refs(own ownPolicies, as groupAssignments) []policyRef {
	var out []policyRef
	g := c.resourceGroup
	add := func(id *entity.ResourcePolicyID, r policyRef) {
		if id != nil {
			r.id = *id
			out = append(out, r)
		}
	}
	add(own.project, policyRef{proj: &c.projectID})
	add(as.policies.project, policyRef{proj: &c.projectID, group: &g})
	add(&own.user, policyRef{user: &c.userID})
	add(as.policies.user, policyRef{user: &c.userID, group: &g})
	add(own.domain, policyRef{dom: &c.domainID})
	add(as.policies.domain, policyRef{dom: &c.domainID, group: &g})
	return out
}

func (s *Store) assignments(ctx context.Context, tx pgx.Tx, c created) (groupAssignments, error) {
	var out groupAssignments
	profiles, policies := &out.profiles, &out.policies
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Create) }
	p, found, err := db.Optional(s.q.GetProjectGroupProfile(ctx, tx, sqlgen.GetProjectGroupProfileParams{ProjectID: c.projectID, ResourceGroupID: c.resourceGroup}))
	if err != nil {
		return out, wrap(err)
	}
	if found {
		profiles.project, policies.project = p.SessionProfileID, p.ResourcePolicyID
	}
	u, found, err := db.Optional(s.q.GetUserGroupProfile(ctx, tx, sqlgen.GetUserGroupProfileParams{UserID: c.userID, ResourceGroupID: c.resourceGroup}))
	if err != nil {
		return out, wrap(err)
	}
	if found {
		profiles.user, policies.user = u.SessionProfileID, u.ResourcePolicyID
	}
	d, found, err := db.Optional(s.q.GetDomainGroupProfile(ctx, tx, sqlgen.GetDomainGroupProfileParams{DomainID: c.domainID, ResourceGroupID: c.resourceGroup}))
	if err != nil {
		return out, wrap(err)
	}
	if found {
		profiles.domain, policies.domain = d.SessionProfileID, d.ResourcePolicyID
	}
	return out, nil
}

// targetProfile is the profile of a target: the one linked to the resource group when there is
// one, else the profile of the target itself.
func targetProfile(assigned, own *entity.SessionProfileID) *entity.SessionProfileID {
	if assigned != nil {
		return assigned
	}
	return own
}

// profile reads one session profile with its slots and mounts.
func (s *Store) profile(ctx context.Context, tx pgx.Tx, id *entity.SessionProfileID) ([]session.Profile, error) {
	if id == nil {
		return nil, nil
	}
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Create) }
	r, err := s.q.GetSessionProfile(ctx, tx, *id)
	if err != nil {
		return nil, wrap(err)
	}
	p := session.Profile{ImageID: r.KernelImageID, SupplementaryGIDs: r.SupplementaryGids}
	if r.ContainerUid.Valid {
		p.UID = &r.ContainerUid.Int32
	}
	if r.ContainerMainGid.Valid {
		p.MainGID = &r.ContainerMainGid.Int32
	}
	if r.UseSudo.Valid {
		p.UseSudo = &r.UseSudo.Bool
	}
	if r.ClusterMode.Valid {
		m := session.ClusterMode(r.ClusterMode.String)
		p.ClusterMode = &m
	}
	if r.InterpolationDelimiters != nil {
		var delims []session.Delimiter
		if err := json.Unmarshal(r.InterpolationDelimiters, &delims); err != nil {
			return nil, err
		}
		p.Interpolation = &session.Interpolation{Delimiters: delims}
	}
	if r.KernelSharedMemory.Valid {
		p.Shmem = &r.KernelSharedMemory.Int64
	}
	if r.KernelStartupCommand.Valid {
		p.StartupCommand = &r.KernelStartupCommand.String
	}
	if r.KernelBootstrapScript.Valid {
		p.BootstrapScript = &r.KernelBootstrapScript.String
	}
	if r.KernelBatchTimeoutSeconds.Valid {
		p.BatchTimeoutSec = &r.KernelBatchTimeoutSeconds.Int32
	}
	var environ map[string]string
	if len(r.KernelEnviron) > 0 {
		if err := json.Unmarshal(r.KernelEnviron, &environ); err != nil {
			return nil, err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(environ)) {
		p.Environ = append(p.Environ, session.EnvironInput{Key: k, Value: environ[k]})
	}
	slots, err := s.q.ListSessionProfileSlots(ctx, tx, *id)
	if err != nil {
		return nil, wrap(err)
	}
	for _, sl := range slots {
		p.Slots = append(p.Slots, session.SlotInput{SlotName: sl.SlotName, Quantity: sl.Quantity})
	}
	mounts, err := s.q.ListSessionProfileMounts(ctx, tx, *id)
	if err != nil {
		return nil, wrap(err)
	}
	for _, m := range mounts {
		mi := session.MountInput{VFolderID: m.VfolderID}
		if m.Subpath.Valid {
			mi.Subpath = &m.Subpath.String
		}
		if m.MountDestination.Valid {
			mi.MountDestination = &m.MountDestination.String
		}
		if m.MountPermission.Valid {
			mi.Permission = &m.MountPermission.String
		}
		p.Mounts = append(p.Mounts, mi)
	}
	return []session.Profile{p}, nil
}

// profiles lists the profiles in the order the values are taken: the project, the personal
// values of the user, the user, the domain, then the resource group.
func (s *Store) profiles(ctx context.Context, tx pgx.Tx, ids []*entity.SessionProfileID, personal session.Profile) ([]session.Profile, error) {
	var out []session.Profile
	for i, id := range ids {
		if i == 1 {
			out = append(out, personal)
		}
		p, err := s.profile(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, p...)
	}
	return out, nil
}

// settleSlots resolves the names of the slots of the plan, and checks that every group asks
// every required slot above 0.
func (s *Store) settleSlots(ctx context.Context, tx pgx.Tx, c *created) error {
	op := errcode.Create
	var names []string
	for _, g := range c.plan.Groups {
		for _, r := range g.Resources {
			if !slices.Contains(names, r.SlotName) {
				names = append(names, r.SlotName)
			}
		}
	}
	rows, err := s.q.ListResourceSlotTypes(ctx, tx, names)
	if err != nil {
		return db.TranslateError(err, session.Type(), op)
	}
	c.slotTypes = make(map[string]entity.ResourceSlotTypeID, len(rows))
	for _, r := range rows {
		c.slotTypes[r.SlotName] = r.ID
	}
	for _, n := range names {
		if _, ok := c.slotTypes[n]; !ok {
			return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg("resource slot " + n + " is not known")
		}
	}
	required, err := s.q.ListRequiredResourceSlotTypes(ctx, tx)
	if err != nil {
		return db.TranslateError(err, session.Type(), op)
	}
	requiredNames := make([]string, len(required))
	for i, r := range required {
		requiredNames[i] = r.SlotName
	}
	for _, g := range c.plan.Groups {
		for _, r := range required {
			if !slices.ContainsFunc(g.Resources, func(x session.SlotInput) bool { return x.SlotName == r.SlotName }) {
				return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).
					WithMsg("kernel group " + g.Role + " does not request the required slot " + r.SlotName)
			}
		}
		if why := resourceopts.RequiredSlotRefusal(requiredNames, g.Resources, g.CudaDevices); why != "" {
			return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg("kernel group " + g.Role + ": " + why)
		}
	}
	return nil
}

// settleImages reads the image of each group; an image must be ready.
func (s *Store) settleImages(ctx context.Context, tx pgx.Tx, c *created) error {
	c.images = make(map[entity.ImageID]sqlgen.GetCreateImageRow, len(c.plan.Groups))
	for _, g := range c.plan.Groups {
		if _, ok := c.images[g.ImageID]; ok {
			continue
		}
		img, err := s.q.GetCreateImage(ctx, tx, sqlgen.GetCreateImageParams{Label: image.LabelServicePorts, ID: g.ImageID})
		if err != nil {
			return db.TranslateError(err, entity.ImageKind{}.Type(), errcode.Create)
		}
		if img.State != "ready" {
			return errcode.NewEntity(session.Type(), errcode.Create, errcode.InvalidInput).WithMsg("the image is not ready")
		}
		c.images[g.ImageID] = img
	}
	return nil
}

// checkPolicies reads the resource policies that apply and the pending sessions of the user,
// and calls the rule of the domain.
func (s *Store) checkPolicies(ctx context.Context, tx pgx.Tx, c created, refs []policyRef) error {
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Create) }
	owners := []uuid.UUID{c.userID.UUID(), c.projectID.UUID(), c.domainID.UUID()}
	if err := s.q.LockCreateOwners(ctx, tx, owners); err != nil {
		return wrap(err)
	}
	policies := make([]session.Policy, 0, len(refs))
	for _, ref := range refs {
		id := ref.id
		r, err := s.q.GetResourcePolicy(ctx, tx, id)
		if err != nil {
			return wrap(err)
		}
		p := session.Policy{
			MaxContainersPerSession: int4(r.MaxContainersPerSession),
			MaxPendingSessionCount:  int4(r.MaxPendingSessionCount),
			MaxTier:                 int4(r.MaxTier),
			UIDMin:                  int4(r.ContainerUidMin),
			UIDMax:                  int4(r.ContainerUidMax),
		}
		if r.AllowSudo.Valid {
			p.AllowSudo = &r.AllowSudo.Bool
		}
		if r.HasPendingResourceLimit {
			limits, err := s.q.ListPendingResourceLimits(ctx, tx, id)
			if err != nil {
				return wrap(err)
			}
			p.PendingLimits = make(map[string]*big.Rat, len(limits))
			for _, l := range limits {
				q, ok := new(big.Rat).SetString(l.Quantity)
				if !ok {
					return fmt.Errorf("pending limit of %s: %q is not a number", l.SlotName, l.Quantity)
				}
				p.PendingLimits[l.SlotName] = q
			}
		}
		if p.Pending, err = s.pendingOf(ctx, tx, ref); err != nil {
			return err
		}
		policies = append(policies, p)
	}
	return session.CheckPolicies(c.plan, policies)
}

// pendingOf counts the pending sessions of the owner of a policy place, in the resource group
// of the place or in every one.
func (s *Store) pendingOf(ctx context.Context, tx pgx.Tx, ref policyRef) (session.PendingUsage, error) {
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Create) }
	user, proj, dom, group := nullID(ref.user), nullID(ref.proj), nullID(ref.dom), nullID(ref.group)
	count, err := s.q.CountPendingSessions(ctx, tx, sqlgen.CountPendingSessionsParams{UserID: user, ProjectID: proj, DomainID: dom, ResourceGroupID: group})
	if err != nil {
		return session.PendingUsage{}, wrap(err)
	}
	held, err := s.q.ListPendingRequestedSlots(ctx, tx, sqlgen.ListPendingRequestedSlotsParams{UserID: user, ProjectID: proj, DomainID: dom, ResourceGroupID: group})
	if err != nil {
		return session.PendingUsage{}, wrap(err)
	}
	usage := session.PendingUsage{Count: count, Slots: make(map[string]*big.Rat, len(held))}
	for _, h := range held {
		q, ok := new(big.Rat).SetString(h.Requested)
		if !ok {
			return session.PendingUsage{}, fmt.Errorf("pending slots of %s: %q is not a number", h.SlotName, h.Requested)
		}
		usage.Slots[h.SlotName] = q
	}
	return usage, nil
}

func int4(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

// settleReferences checks the network, the session group, the dependencies, the designated
// agents, the device models and the folders the request names, and settles the network type.
func (s *Store) settleReferences(ctx context.Context, tx pgx.Tx, in session.CreateInput, c *created) error {
	op := errcode.Create
	bad := func(msg string) error {
		return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), op) }
	switch {
	case in.NetworkID != nil:
		n, err := s.q.GetCreateNetwork(ctx, tx, *in.NetworkID)
		if err != nil {
			return db.TranslateError(err, entity.NetworkKind{}.Type(), op)
		}
		if n.State != "ready" || n.ProjectID != in.ProjectID || n.PurgeRequested {
			return bad("the network is not a ready network of the project")
		}
		if n.Owned {
			return bad("the network belongs to another session")
		}
		c.network, c.networkType = in.NetworkID, session.NetworkPersistent
	case c.hostNetwork:
		c.networkType = session.NetworkHost
	default:
		c.networkType = session.NetworkVolatile
		c.ownsNetwork = c.networkDriver != "" && c.plan.ClusterSize > 1
		if c.networkDriver == "" && c.plan.ClusterSize > 1 {
			slog.WarnContext(ctx, "the resource group names no network driver: the session gets no network of its own and its kernels do not resolve each other",
				"session", c.plan.Name, "resource_group", c.resourceGroup.UUID())
		}
	}
	if in.SessionGroupID != nil {
		g, err := s.q.GetCreateSessionGroup(ctx, tx, *in.SessionGroupID)
		if err != nil {
			return db.TranslateError(err, entity.SessionGroupKind{}.Type(), op)
		}
		if g.DeletedAt.Valid || g.ProjectID != in.ProjectID || g.OwnerUserID != c.userID {
			return bad("the session group is not a session group of the owner in the project")
		}
	}
	if len(in.Dependencies) > 0 {
		ids := make([]uuid.UUID, len(in.Dependencies))
		for i, d := range in.Dependencies {
			ids[i] = d.UUID()
		}
		n, err := s.q.CountExistingSessions(ctx, tx, uniqueUUIDs(ids))
		if err != nil {
			return wrap(err)
		}
		if int(n) != len(uniqueUUIDs(ids)) {
			return bad("a session this session depends on does not exist")
		}
	}
	if len(in.AgentIDs) > 0 {
		ids := make([]uuid.UUID, len(in.AgentIDs))
		for i, a := range in.AgentIDs {
			ids[i] = a.UUID()
		}
		n, err := s.q.CountAgentsOfResourceGroup(ctx, tx, sqlgen.CountAgentsOfResourceGroupParams{Ids: uniqueUUIDs(ids), ResourceGroupID: c.resourceGroup})
		if err != nil {
			return wrap(err)
		}
		if int(n) != len(uniqueUUIDs(ids)) {
			return bad("an agent is not an agent of the resource group")
		}
	}
	if err := s.lockDeviceModels(ctx, tx, *c); err != nil {
		return err
	}
	if err := s.checkDeviceModels(ctx, tx, *c); err != nil {
		return err
	}
	var folders []uuid.UUID
	for _, g := range c.plan.Groups {
		for _, m := range g.Mounts {
			folders = append(folders, m.VFolderID.UUID())
		}
	}
	if len(folders) > 0 {
		rows, err := s.q.ListExistingVFolders(ctx, tx, uniqueUUIDs(folders))
		if err != nil {
			return wrap(err)
		}
		if len(rows) != len(uniqueUUIDs(folders)) {
			return bad("a vfolder does not exist")
		}
		names := make(map[entity.VFolderID]string, len(rows))
		for _, r := range rows {
			names[r.ID] = r.Name
		}
		for gi := range c.plan.Groups {
			mounts := c.plan.Groups[gi].Mounts
			for mi := range mounts {
				mounts[mi] = mounts[mi].WithDefaultDestination(names[mounts[mi].VFolderID])
			}
			if err := session.CheckMountDestinations(mounts); err != nil {
				return err
			}
		}
	}
	return nil
}

func uniqueUUIDs(ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func nullID[K entity.Kind](id *entity.ID[K]) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: true}
}

// reference is a permission a create asks on an entity it refers to: the READ, or the UPDATE
// beside it for a vfolder mounted read write.
type reference struct {
	id     entity.RuntimeID
	update bool
}

func (r reference) operation() rbac.SingleOp {
	if r.update {
		return session.ReferenceUpdateOperation(r.id.Type)
	}
	return session.ReferenceReadOperation(r.id.Type)
}

// mountReferences are the permissions a mount of a vfolder asks.
func mountReferences(m session.MountInput) []reference {
	id := m.VFolderID.Runtime()
	refs := []reference{{id: id}}
	if vfolder.RequestedMountPermission(m.Permission) == vfolder.MountReadWrite {
		refs = append(refs, reference{id: id, update: true})
	}
	return refs
}

// namedReferences lists the permissions a create asks on the entities the request names, in the
// kernel groups the request makes (none for an input the create rejects): the images, the
// virtual folders, the network, the session group and the sessions this session depends on.
func namedReferences(in session.CreateInput) []reference {
	var refs []reference
	groups, err := in.Groups()
	if err != nil {
		return nil
	}
	for _, g := range groups {
		if g.ImageID != nil {
			refs = append(refs, reference{id: g.ImageID.Runtime()})
		}
		for _, m := range g.Mounts {
			refs = append(refs, mountReferences(m)...)
		}
	}
	if in.NetworkID != nil {
		refs = append(refs, reference{id: in.NetworkID.Runtime()})
	}
	if in.SessionGroupID != nil {
		refs = append(refs, reference{id: in.SessionGroupID.Runtime()})
	}
	for _, d := range in.Dependencies {
		refs = append(refs, reference{id: d.Runtime()})
	}
	return uniqueRefs(refs)
}

func uniqueRefs(refs []reference) []reference {
	out := make([]reference, 0, len(refs))
	for _, ref := range refs {
		if !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	return out
}

// checkProfileReferences asks the permissions on the entities a profile fills in (an image or a
// virtual folder the request does not name, or a read write mount of one it names read only).
// The request's own references are decided by the pipeline before the write
// (`createWrite.References`); these are known only after the profiles are resolved, so the gate
// is asked here.
func (s *Store) checkProfileReferences(ctx context.Context, tx pgx.Tx, in session.CreateInput, c created) error {
	var refs []reference
	for _, g := range c.plan.Groups {
		refs = append(refs, reference{id: g.ImageID.Runtime()})
		for _, m := range g.Mounts {
			refs = append(refs, mountReferences(m)...)
		}
	}
	named := namedReferences(in)
	for _, ref := range uniqueRefs(refs) {
		if slices.Contains(named, ref) {
			continue
		}
		if err := s.gate.Single(ctx, tx, ref.operation(), ref.id); err != nil {
			return err
		}
	}
	return nil
}

// checkMounts refuses a mount of the plan above what the user of the session may mount, one
// no storage policy lets the user mount (vfolder.CheckMount), or a read write mount of a vfolder
// the user of the session does not hold the UPDATE of.
func (s *Store) checkMounts(ctx context.Context, tx pgx.Tx, c created) error {
	var folders []entity.VFolderID
	for _, g := range c.plan.Groups {
		for _, m := range g.Mounts {
			folders = append(folders, m.VFolderID)
		}
	}
	if len(folders) == 0 {
		return nil
	}
	rows, err := s.mounts.Access(ctx, tx, c.userID, folders)
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Create)
	}
	held, err := s.heldBySessionUser(ctx, tx, c, folders)
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Create)
	}
	for _, g := range c.plan.Groups {
		for _, m := range g.Mounts {
			access := mountAccess(rows[m.VFolderID])
			access.Readable = held[m.VFolderID].Covers(rbac.PermissionRead)
			requested := vfolder.RequestedMountPermission(m.Permission)
			if err := vfolder.CheckMount(errcode.Create, m.VFolderID, requested, access); err != nil {
				return err
			}
			if requested == vfolder.MountReadWrite && !held[m.VFolderID].Covers(rbac.PermissionUpdate) {
				return errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.Forbidden).WithMsg(fmt.Sprintf(
					"vfolder %s: the user of the session may not update it, which does not allow a read write mount", m.VFolderID))
			}
		}
	}
	return nil
}

// heldBySessionUser reads the READ and the UPDATE the user of the session holds on each folder.
// The gate has decided them for the acting user only, so another user of the session is read
// here, with the system role of its row: a superadmin holds both and a monitor the READ of
// every vfolder, as the gate has them.
func (s *Store) heldBySessionUser(ctx context.Context, tx pgx.Tx, c created, folders []entity.VFolderID) (map[entity.VFolderID]rbac.Permission, error) {
	out := make(map[entity.VFolderID]rbac.Permission, len(folders))
	acting, ok := requestctx.ActingUser(ctx)
	role := user.Role(c.userRole)
	var all rbac.Permission
	switch {
	case (ok && acting.ID == c.userID) || role == user.RoleSuperadmin:
		all = rbac.PermissionRead | rbac.PermissionUpdate
	case role == user.RoleMonitor:
		all = rbac.PermissionRead
	}
	if all != 0 {
		for _, id := range folders {
			out[id] = all
		}
		return out, nil
	}
	ids := make([]entity.RuntimeID, len(folders))
	for i, id := range folders {
		ids[i] = id.Runtime()
	}
	owned, err := s.reader.Owned(ctx, tx, requestctx.ActorUser{ID: c.userID, Role: rbac.User}, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range folders {
		out[id] = owned[id.Runtime()]
	}
	return out, nil
}

// mountAccess is what the rows say of a mount; Readable is left to the caller.
func mountAccess(a vfoldermount.Access) vfolder.MountAccess {
	out := vfolder.MountAccess{
		PersonalOwner: a.PersonalOwner, Default: vfolder.MountPermission(a.DefaultPermission), StorageAllowed: a.StorageAllowed,
	}
	if a.Policy != nil {
		policy := vfolder.MountPermission(*a.Policy)
		out.Policy = &policy
	}
	return out
}
