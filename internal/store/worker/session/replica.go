package workersession

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/common/sessionprofile"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// Scheduling defaults of a resource group that has no scheduling profile: the column defaults
// of scheduling_profiles, as in the session create of the API server.
const (
	defaultTier     int32 = 10
	defaultPriority int32 = 0
)

// replicaNamePrefix starts the name of the session of a replica; the rest is the id of the
// replica.
const replicaNamePrefix = "replica-"

// networkNamePrefix starts the name of the network a session owns.
const networkNamePrefix = "session-"

// ReplicaSessions makes and ends the sessions of the replicas of a deployment in the
// transaction of the caller (`workerdeployment.Sessions`). It follows the rules of the session
// create of the API server: the plan comes from `session.CreateInput.Resolve` (the GPU slots are
// converted, the content of the revision gives the account), the slots, the image, the folders and the
// agents are checked, and the session, its kernel groups, kernels and requested allocations are
// written with the node of the permission graph (owned and governed by the project and the
// owner) and the first history rows. Unlike the session create, it takes every environment
// variable name a kernel takes (`session.CreateInput.ValidateReplica`). It checks no permission
// and no resource policy: the deployment was made under the permission of its creator. A request
// a rule refuses is answered as a refusal and writes nothing.
//
// A session of more than one kernel on a network of its own owns a network of the
// `network_driver` of its resource group (none: no network, the kernels of the session do not
// resolve each other, and a Warn line says so).
type ReplicaSessions struct {
	q        *sqlgen.Queries
	profiles *sessionprofile.Reader
	graph    *graph.Writer
	history  *history.Writer
	objects  *runtimeobject.Writer
	usage    *replicausage.Reader
}

// NewReplicaSessions returns the creation and termination of replica sessions.
func NewReplicaSessions() *ReplicaSessions {
	return &ReplicaSessions{q: sqlgen.New(), profiles: sessionprofile.New(), graph: graph.New(), history: history.New(), objects: runtimeobject.New(), usage: replicausage.New()}
}

// Create makes the session of a replica.
func (r *ReplicaSessions) Create(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (deployment.SessionResult, error) {
	c, err := r.settle(ctx, tx, in, admitSession)
	if err != nil {
		return deployment.SessionResult{}, err
	}
	if c.refusal != "" {
		return deployment.SessionResult{Rejected: c.refusal}, nil
	}
	w := replicaCreate{r: r, in: in, c: c, kernels: new([]uuid.UUID), directories: new([]history.StateChange)}
	id, err := row.Create(ctx, r.graph, tx, w)
	if err != nil {
		return deployment.SessionResult{}, fmt.Errorf("create the session of the replica %s: %w", in.ReplicaID, err)
	}
	var wakes []entity.Type
	if c.ownsNetwork {
		wakes = append(wakes, network.Type())
	}
	if len(*w.directories) > 0 {
		wakes = append(wakes, vfolder.UserDirectoryType())
	}
	return deployment.SessionResult{SessionID: id, Wakes: wakes}, nil
}

// Terminate requests the end of the sessions: desired_state becomes terminated, and
// force_requested_at is set for a force. A session that is finished, or whose termination is
// requested (without a force), is left as it is. The change is recorded in the history.
func (r *ReplicaSessions) Terminate(ctx context.Context, tx pgx.Tx, ids []entity.SessionID, force bool) error {
	if len(ids) == 0 {
		return nil
	}
	list := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		list[i] = id.UUID()
	}
	locked, err := r.q.LockSessionsToTerminate(ctx, tx, list)
	if err != nil {
		return fmt.Errorf("lock the sessions to end: %w", err)
	}
	var asked []uuid.UUID
	var changes []history.DesiredStateChange
	for _, l := range locked {
		cur := session.Session{ID: l.ID, State: session.State(l.State), DesiredState: session.DesiredState(l.DesiredState)}
		if !session.CheckTerminable(cur, force) {
			continue
		}
		asked = append(asked, l.ID.UUID())
		if cur.DesiredState != session.DesiredTerminated {
			changes = append(changes, history.DesiredStateChange{
				Target: l.ID.Runtime(), From: lifecycle.DesiredState(cur.DesiredState), To: lifecycle.DesiredState(session.DesiredTerminated)})
		}
	}
	if len(asked) == 0 {
		return nil
	}
	if err := r.q.RequestTerminateSessions(ctx, tx, sqlgen.RequestTerminateSessionsParams{Ids: asked, Force: force}); err != nil {
		return fmt.Errorf("request the end of the sessions: %w", err)
	}
	for _, c := range changes {
		if err := r.history.RecordDesiredState(ctx, tx, c); err != nil {
			return err
		}
	}
	return nil
}

// settled is what a create settled from the request and the rows it reads.
type settled struct {
	// refusal is the reason a rule refused the request; empty when none did.
	refusal     string
	plan        session.Plan
	handler     []byte
	networkType session.NetworkType
	// ownsNetwork is true for a volatile session of more than one kernel in a resource group
	// with a network driver, the driver the network is made with.
	ownsNetwork   bool
	networkDriver string
	slotTypes     map[string]entity.ResourceSlotTypeID
	images        map[entity.ImageID]sqlgen.GetReplicaImageRow
}

// admission is what the resource policies are checked for.
type admission int

const (
	// admitSession counts the new session as a pending one.
	admitSession admission = iota
	// admitContent checks the values of the content alone: it makes no session.
	admitContent
)

// settle builds the plan of the session of a replica and reads what it refers to. A rule that
// refuses the request sets settled.refusal.
func (r *ReplicaSessions) settle(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession, admit admission) (settled, error) {
	var c settled
	owner, found, err := db.Optional(r.q.GetReplicaOwner(ctx, tx, in.OwnerID))
	if err != nil {
		return c, fmt.Errorf("read the owner of the replica: %w", err)
	}
	if !found || owner.State != "ready" || owner.DomainID != in.DomainID {
		c.refusal = "the owner is not a ready user of the domain"
		return c, nil
	}
	project, found, err := db.Optional(r.q.GetReplicaProject(ctx, tx, in.ProjectID))
	if err != nil {
		return c, fmt.Errorf("read the project of the replica: %w", err)
	}
	if !found || project.State != "ready" || project.DomainID != owner.DomainID {
		c.refusal = "the project is not a ready project of the domain of the owner"
		return c, nil
	}
	rg, found, err := db.Optional(r.q.GetReplicaResourceGroup(ctx, tx, in.ResourceGroupID))
	if err != nil {
		return c, fmt.Errorf("read the resource group of the replica: %w", err)
	}
	ids := deploymentIDs{project: in.ProjectID, user: in.OwnerID, domain: in.DomainID, group: in.ResourceGroupID}
	usable, err := r.q.IsReplicaGroupUsable(ctx, tx, sqlgen.IsReplicaGroupUsableParams{
		ProjectID: ids.project, ResourceGroupID: ids.group, DomainID: ids.domain, UserID: ids.user.UUID()})
	if err != nil {
		return c, fmt.Errorf("check the resource group of the replica: %w", err)
	}
	if !found || !rg.IsActive || !usable.Bool {
		c.refusal = "the resource group is not usable by the project and the domain, or the owner is not a member of the project"
		return c, nil
	}
	if !session.AllowsKind(rg.AllowedSessionTypes, session.KindInference) {
		c.refusal = session.KindRefusal(session.KindInference)
		return c, nil
	}
	req, err := r.request(ctx, tx, in)
	if err != nil || req.refusal != "" {
		c.refusal = req.refusal
		return c, err
	}
	domain, err := r.q.GetReplicaDomain(ctx, tx, in.DomainID)
	if err != nil {
		return c, fmt.Errorf("read the domain of the replica: %w", err)
	}
	assigned, err := r.profiles.AssignedPolicies(ctx, tx, sessionprofile.Targets{Project: ids.project, User: ids.user, Domain: ids.domain, ResourceGroup: ids.group})
	if err != nil {
		return c, err
	}
	c.plan, err = r.plan(req.input, rg, in)
	if err != nil {
		c.refusal = err.Error()
		return c, nil
	}
	scope := policyScope{ids: ids, owners: owners{project: project, user: owner, domain: domain}, assigned: assigned, admit: admit}
	if c.refusal, err = r.checkPolicies(ctx, tx, scope, c.plan); err != nil || c.refusal != "" {
		return c, err
	}
	c.handler = rg.HandlerOptions
	if len(c.handler) == 0 {
		c.handler = []byte("{}")
	}
	c.networkType = session.NetworkVolatile
	switch {
	case rg.UseHostNetwork:
		c.networkType = session.NetworkHost
	default:
		c.networkDriver = rg.NetworkDriver.String
		c.ownsNetwork = rg.NetworkDriver.Valid && c.plan.ClusterSize > 1
		if !rg.NetworkDriver.Valid && c.plan.ClusterSize > 1 {
			slog.WarnContext(ctx, "the resource group names no network driver: the session gets no network of its own and its kernels do not resolve each other",
				"session", c.plan.Name, "resource_group", in.ResourceGroupID.UUID())
		}
	}
	for _, check := range []func(context.Context, pgx.Tx, *settled) (string, error){r.settleSlots, r.settleImages} {
		if c.refusal, err = check(ctx, tx, &c); err != nil || c.refusal != "" {
			return c, err
		}
	}
	c.refusal, err = r.settleReferences(ctx, tx, &c, in)
	return c, err
}

// plan settles the values of the request with the rules of the session create and sets what a
// replica adds to them: the kind and the startup command.
func (r *ReplicaSessions) plan(input session.CreateInput, rg sqlgen.GetReplicaResourceGroupRow, in deployment.ReplicaSession) (session.Plan, error) {
	defaults := session.Defaults{Tier: defaultTier, Priority: defaultPriority, IsPreemptible: true, AgentSelectionPolicy: session.AgentSelectionPolicy(in.AgentSelectionPolicy)}
	if rg.DefaultTier.Valid {
		defaults.Tier, defaults.Priority, defaults.IsPreemptible = rg.DefaultTier.Int32, rg.DefaultPriority.Int32, rg.DefaultIsPreemptible.Bool
		defaults.CudaShareUnitMemory = rg.CudaShareUnitMemory.Int64
	}
	if err := input.ValidateReplica(); err != nil {
		return session.Plan{}, err
	}
	// The revision is complete: its content stands as the only profile, so a value it does not
	// set takes the default.
	content := in.Content
	profiles := []session.Profile{{
		UID: content.UID, MainGID: content.MainGID, SupplementaryGIDs: content.SupplementaryGIDs,
		UseSudo: &content.UseSudo, Interpolation: content.Interpolation,
	}}
	p, err := input.Resolve(defaults, profiles, *input.Name)
	if err != nil {
		return session.Plan{}, err
	}
	// ValidateReplica allows only interactive and batch sessions, so the kind is set after Resolve.
	p.Kind = session.KindInference
	for i := range p.Groups {
		p.Groups[i].StartupCommand = in.StartupCommand
	}
	return p, nil
}

// request is the input of a session create made from a replica, or the reason it cannot be made.
type request struct {
	input   session.CreateInput
	refusal string
}

// request turns the replica into the input of a session create, reading the names of the slot
// types of the revision.
func (r *ReplicaSessions) request(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (request, error) {
	if in.ImageID == nil {
		return request{refusal: "the revision has no image"}, nil
	}
	ids := make([]uuid.UUID, len(in.Resources))
	for i, s := range in.Resources {
		ids[i] = s.TypeID.UUID()
	}
	named, err := r.q.ListSlotTypeNames(ctx, tx, ids)
	if err != nil {
		return request{}, fmt.Errorf("read the slot types of the revision: %w", err)
	}
	names := make(map[entity.ResourceSlotTypeID]string, len(named))
	for _, n := range named {
		names[n.ID] = n.SlotName
	}
	slots := make([]session.SlotInput, 0, len(in.Resources))
	for _, s := range in.Resources {
		name, ok := names[s.TypeID]
		if !ok {
			return request{refusal: fmt.Sprintf("the resource slot type %s does not exist", s.TypeID)}, nil
		}
		slots = append(slots, session.SlotInput{SlotName: name, Quantity: s.Quantity})
	}
	// The cuda.mem of a revision of devices is 0, which the conversion takes as no request.
	if in.CudaDevices > 0 {
		slots = append(slots, session.SlotInput{SlotName: session.SlotCudaDevice, Quantity: strconv.Itoa(int(in.CudaDevices))})
	}
	environ, err := environInputs(in.Environ)
	if err != nil {
		return request{refusal: "the environment of the revision is not an object of text values"}, nil
	}
	shmem, err := resourceopts.StoredShmem(in.ResourceOpts)
	if err != nil {
		return request{refusal: err.Error()}, nil
	}
	name := replicaNamePrefix + in.ReplicaID.UUID().String()
	size, mode, policy := in.ClusterSize, session.ClusterMode(in.ClusterMode), session.AgentSelectionPolicy(in.AgentSelectionPolicy)
	return request{input: session.CreateInput{
		ProjectID: in.ProjectID, UserID: &in.OwnerID, Name: &name,
		ClusterSize: &size, ClusterMode: &mode, AgentSelectionPolicy: &policy,
		ResourceGroupID: &in.ResourceGroupID, AgentIDs: in.AgentIDs, SessionGroupID: &in.SessionGroupID, CallbackURL: in.CallbackURL,
		KernelGroup: session.KernelGroupInput{
			ImageID: in.ImageID, DeviceModelID: in.DeviceModelID, Resources: slots, Shmem: shmem, Environ: environ, Mounts: mountInputs(in.Mounts), BootstrapScript: in.BootstrapScript,
		},
	}}, nil
}

// environInputs reads the environment of a revision, a JSON object of text values (null or
// empty: none), in the order of the names.
func environInputs(raw []byte) ([]session.EnvironInput, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	out := make([]session.EnvironInput, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, session.EnvironInput{Key: k, Value: m[k]})
	}
	return out, nil
}

func mountInputs(mounts []deployment.Mount) []session.MountInput {
	var out []session.MountInput
	for _, m := range mounts {
		if m.VFolderID == nil {
			continue
		}
		perm := m.Permission
		out = append(out, session.MountInput{VFolderID: *m.VFolderID, Subpath: m.Subpath, MountDestination: m.Destination, Permission: &perm})
	}
	return out
}

// settleSlots resolves the names of the slots of the plan, and checks that every group asks
// every required slot.
func (r *ReplicaSessions) settleSlots(ctx context.Context, tx pgx.Tx, c *settled) (string, error) {
	var names []string
	for _, g := range c.plan.Groups {
		for _, s := range g.Resources {
			if !slices.Contains(names, s.SlotName) {
				names = append(names, s.SlotName)
			}
		}
	}
	rows, err := r.q.ListEnabledSlotTypes(ctx, tx, names)
	if err != nil {
		return "", fmt.Errorf("read the slot types: %w", err)
	}
	c.slotTypes = make(map[string]entity.ResourceSlotTypeID, len(rows))
	for _, s := range rows {
		c.slotTypes[s.SlotName] = s.ID
	}
	for _, n := range names {
		if _, ok := c.slotTypes[n]; !ok {
			return "resource slot " + n + " is not known", nil
		}
	}
	required, err := r.q.ListRequiredSlotTypes(ctx, tx)
	if err != nil {
		return "", fmt.Errorf("read the required slot types: %w", err)
	}
	for _, g := range c.plan.Groups {
		for _, s := range required {
			if !slices.ContainsFunc(g.Resources, func(x session.SlotInput) bool { return x.SlotName == s.SlotName }) {
				return "kernel group " + g.Role + " does not request the required slot " + s.SlotName, nil
			}
		}
	}
	return "", nil
}

// settleImages reads the image of each group; an image must be ready.
func (r *ReplicaSessions) settleImages(ctx context.Context, tx pgx.Tx, c *settled) (string, error) {
	c.images = make(map[entity.ImageID]sqlgen.GetReplicaImageRow, len(c.plan.Groups))
	for _, g := range c.plan.Groups {
		if _, ok := c.images[g.ImageID]; ok {
			continue
		}
		img, found, err := db.Optional(r.q.GetReplicaImage(ctx, tx, sqlgen.GetReplicaImageParams{Label: image.LabelServicePorts, ID: g.ImageID}))
		if err != nil {
			return "", fmt.Errorf("read the image: %w", err)
		}
		if !found {
			return "the image does not exist", nil
		}
		if img.State != "ready" {
			return "the image is not ready", nil
		}
		c.images[g.ImageID] = img
	}
	return "", nil
}

// settleReferences checks the folders and the designated agents, and gives each mount its
// default destination.
func (r *ReplicaSessions) settleReferences(ctx context.Context, tx pgx.Tx, c *settled, in deployment.ReplicaSession) (string, error) {
	if len(in.AgentIDs) > 0 {
		ids := make([]uuid.UUID, len(in.AgentIDs))
		for i, a := range in.AgentIDs {
			ids[i] = a.UUID()
		}
		ids = unique(ids)
		n, err := r.q.CountResourceGroupAgents(ctx, tx, sqlgen.CountResourceGroupAgentsParams{Ids: ids, ResourceGroupID: in.ResourceGroupID})
		if err != nil {
			return "", fmt.Errorf("read the agents: %w", err)
		}
		if int(n) != len(ids) {
			return "an agent is not an agent of the resource group", nil
		}
	}
	var folders []uuid.UUID
	for _, g := range c.plan.Groups {
		for _, m := range g.Mounts {
			folders = append(folders, m.VFolderID.UUID())
		}
	}
	if len(folders) == 0 {
		return "", nil
	}
	folders = unique(folders)
	rows, err := r.q.ListLiveVFolders(ctx, tx, folders)
	if err != nil {
		return "", fmt.Errorf("read the folders: %w", err)
	}
	if len(rows) != len(folders) {
		return "a vfolder does not exist", nil
	}
	names := make(map[entity.VFolderID]string, len(rows))
	for _, f := range rows {
		names[f.ID] = f.Name
	}
	for _, g := range c.plan.Groups {
		if err := sessionvalues.SettleMountDestinations(g.Mounts, names); err != nil {
			return err.Error(), nil
		}
	}
	return "", nil
}

func unique(ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// replicaCreate is the row.EntityCreator of the session of a replica.
type replicaCreate struct {
	r  *ReplicaSessions
	in deployment.ReplicaSession
	c  settled
	// kernels collects the ids of the kernels Insert makes, for the first history rows.
	kernels *[]uuid.UUID
	// directories collects the history rows of the user directories Insert made or reset.
	directories *[]history.StateChange
}

func (w replicaCreate) Insert(ctx context.Context, tx pgx.Tx) (entity.SessionID, error) {
	p, q := w.c.plan, w.r.q
	params := sqlgen.CreateReplicaSessionParams{
		Name: p.Name, Tier: p.Tier, IsPreemptible: p.IsPreemptible, Priority: p.Priority,
		ClusterMode: string(p.ClusterMode), ClusterSize: p.ClusterSize, SessionGroupID: &w.in.SessionGroupID,
		ResourceGroupID: w.in.ResourceGroupID, ProjectID: w.in.ProjectID, UserID: &w.in.OwnerID,
		NetworkType: pgtype.Text{String: string(w.c.networkType), Valid: true}, AgentSelectionPolicy: string(p.AgentSelectionPolicy),
		HandlerOptions: w.c.handler, UseSudo: p.UseSudo, ReplicaID: uuid.NullUUID{UUID: w.in.ReplicaID.UUID(), Valid: true},
	}
	if p.CallbackURL != nil {
		params.CallbackUrl = pgtype.Text{String: *p.CallbackURL, Valid: true}
	}
	if p.Interpolation != nil {
		b, err := json.Marshal(p.Interpolation)
		if err != nil {
			return entity.SessionID{}, err
		}
		params.Interpolation = b
	}
	if w.c.ownsNetwork {
		n, err := row.Create(ctx, w.r.graph, tx, ownedNetwork{r: w.r, project: w.in.ProjectID, name: networkNamePrefix + p.Name, driver: w.c.networkDriver})
		if err != nil {
			return entity.SessionID{}, err
		}
		params.NetworkID = &n
	}
	id, err := q.CreateReplicaSession(ctx, tx, params)
	if err != nil {
		return id, fmt.Errorf("insert the session: %w", err)
	}
	if params.NetworkID != nil {
		if err := q.SetNetworkOwner(ctx, tx, sqlgen.SetNetworkOwnerParams{ID: *params.NetworkID, SessionID: &id}); err != nil {
			return id, fmt.Errorf("set the owner of the network: %w", err)
		}
	}
	if err := w.insertGroups(ctx, tx, id); err != nil {
		return id, err
	}
	if err := w.insertApps(ctx, tx, id); err != nil {
		return id, err
	}
	if err := w.recordUserDirectories(ctx, tx, id); err != nil {
		return id, err
	}
	if len(w.in.AgentIDs) > 0 {
		ids := make([]uuid.UUID, len(w.in.AgentIDs))
		for i, a := range w.in.AgentIDs {
			ids[i] = a.UUID()
		}
		if err := q.CreateSessionAgentRelations(ctx, tx, sqlgen.CreateSessionAgentRelationsParams{SessionID: id, AgentIds: unique(ids)}); err != nil {
			return id, fmt.Errorf("link the agents of the session: %w", err)
		}
	}
	return id, nil
}

// insertApps keeps the apps of the image of the main kernel group, as the session create of
// the API server does, from the ports the revision holds.
func (w replicaCreate) insertApps(ctx context.Context, tx pgx.Tx, id entity.SessionID) error {
	main := w.c.plan.MainGroup()
	params := sqlgen.CreateSessionAppsParams{SessionID: id}
	for _, a := range replicaApps(w.in.Content, main) {
		params.Names = append(params.Names, a.Name)
		params.Protocols = append(params.Protocols, string(a.Protocol))
		params.Ports = append(params.Ports, a.Port)
	}
	if err := w.r.q.CreateSessionApps(ctx, tx, params); err != nil {
		return fmt.Errorf("insert the apps of the session: %w", err)
	}
	return nil
}

// imageCommand is the command of the image: the one the revision holds, else, when it is not
// known, the one of the image as it is now.
func imageCommand(content deployment.RevisionContent, img sqlgen.GetReplicaImageRow) []string {
	if content.ImageCommand != nil {
		return content.ImageCommand
	}
	return session.ImageCommand(img.Entrypoint, img.Cmd)
}

// replicaApps are the apps of the main group of a replica, from the ports the revision holds.
func replicaApps(content deployment.RevisionContent, main session.PlannedGroup) []session.App {
	var declared []session.App
	for _, p := range image.ServicePorts(content.ServicePorts) {
		declared = append(declared, session.ImageApp(p.Name, p.Protocol, p.Port))
	}
	return session.Apps(main.PreopenPorts, declared)
}

// insertGroups writes the kernel groups of the plan with their environment, slots and mounts,
// the kernels and the requested allocation of each kernel. The cluster index starts at 1 in
// each role; the local rank starts at 0 over the session.
func (w replicaCreate) insertGroups(ctx context.Context, tx pgx.Tx, id entity.SessionID) error {
	q := w.r.q
	rank := int32(0)
	for _, g := range w.c.plan.Groups {
		img := w.c.images[g.ImageID]
		imageID := g.ImageID
		p := sqlgen.CreateKernelGroupParams{
			SessionID: id, Role: g.Role, ReplicaCount: g.ReplicaCount, ImageID: &imageID,
			ImageName: pgtype.Text{String: img.Name, Valid: true}, Architecture: pgtype.Text{String: img.Architecture, Valid: true},
			PreopenPorts: orEmpty(g.PreopenPorts), CudaDevices: g.CudaDevices, DeviceModelID: g.DeviceModelID,
		}
		if g.Shmem != nil {
			p.Shmem = pgtype.Int8{Int64: *g.Shmem, Valid: true}
		}
		if g.StartupCommand != nil {
			p.StartupCommand = pgtype.Text{String: *g.StartupCommand, Valid: true}
		}
		if g.BootstrapScript != nil {
			p.BootstrapScript = pgtype.Text{String: *g.BootstrapScript, Valid: true}
		}
		// A group with no startup command runs the command of its image: the one a complete
		// revision holds, else the one of the image as it is now.
		if g.StartupCommand == nil || *g.StartupCommand == "" {
			p.RunsImageCommand, p.ImageCommand = true, imageCommand(w.in.Content, img)
		}
		gid, err := q.CreateKernelGroup(ctx, tx, p)
		if err != nil {
			return fmt.Errorf("insert the kernel group %s: %w", g.Role, err)
		}
		if len(g.Environ) > 0 {
			keys, values := make([]string, len(g.Environ)), make([]string, len(g.Environ))
			for i, e := range g.Environ {
				keys[i], values[i] = e.Key, e.Value
			}
			if err := q.CreateKernelGroupEnviron(ctx, tx, sqlgen.CreateKernelGroupEnvironParams{KernelGroupID: gid, Keys: keys, Values: values}); err != nil {
				return fmt.Errorf("insert the environment of %s: %w", g.Role, err)
			}
		}
		sl, err := w.slots(g)
		if err != nil {
			return err
		}
		slotIDs, quantities := sl.ids, sl.quantities
		if err := q.CreateKernelGroupResourceSlots(ctx, tx, sqlgen.CreateKernelGroupResourceSlotsParams{KernelGroupID: gid, SlotTypeIds: slotIDs, Quantities: quantities}); err != nil {
			return fmt.Errorf("insert the slots of %s: %w", g.Role, err)
		}
		if len(g.Mounts) > 0 {
			m := sqlgen.CreateKernelGroupVFolderMountsParams{KernelGroupID: gid}
			for _, mt := range g.Mounts {
				m.VfolderIds = append(m.VfolderIds, mt.VFolderID.UUID())
				m.Subpaths = append(m.Subpaths, deref(mt.Subpath, ""))
				m.Destinations = append(m.Destinations, mt.Destination())
				m.Permissions = append(m.Permissions, deref(mt.Permission, session.DefaultMountPermission))
			}
			if err := q.CreateKernelGroupVFolderMounts(ctx, tx, m); err != nil {
				return fmt.Errorf("insert the mounts of %s: %w", g.Role, err)
			}
		}
		for idx := range g.ReplicaCount {
			kid, err := q.CreateKernel(ctx, tx, sqlgen.CreateKernelParams{
				SessionID: id, KernelGroupID: gid, ClusterIdx: idx + 1, LocalRank: rank,
				ClusterHostname: fmt.Sprintf("%s%d", g.Role, idx+1), SupplementaryGids: orEmpty(w.c.plan.SupplementaryGIDs),
				Uid: optInt4(w.c.plan.UID), MainGid: optInt4(w.c.plan.MainGID),
			})
			if err != nil {
				return fmt.Errorf("insert a kernel of %s: %w", g.Role, err)
			}
			*w.kernels = append(*w.kernels, kid)
			rank++
			if err := q.CreateResourceAllocations(ctx, tx, sqlgen.CreateResourceAllocationsParams{KernelID: kid, SlotTypeIds: slotIDs, Quantities: quantities}); err != nil {
				return fmt.Errorf("insert the allocation of a kernel of %s: %w", g.Role, err)
			}
		}
	}
	return nil
}

// recordUserDirectories makes the user directories of the owner in the `.local` folders of
// projects the session mounts, and sets the failed ones back to creating, as the session create
// of the API server does.
func (w replicaCreate) recordUserDirectories(ctx context.Context, tx pgx.Tx, id entity.SessionID) error {
	q := w.r.q
	made, err := q.RecordUserDirectories(ctx, tx, sqlgen.RecordUserDirectoriesParams{UserID: w.in.OwnerID.UUID(), SessionID: id})
	if err != nil {
		return fmt.Errorf("record the user directories: %w", err)
	}
	reset, err := q.ResetUserDirectories(ctx, tx, sqlgen.ResetUserDirectoriesParams{
		UserID: w.in.OwnerID.UUID(), FinalCodes: finalDirectoryCodes(), SessionID: id,
	})
	if err != nil {
		return fmt.Errorf("reset the user directories: %w", err)
	}
	changes, err := w.r.directoryChanges(ctx, tx, made, reset)
	if err != nil {
		return err
	}
	*w.directories = append(*w.directories, changes...)
	return nil
}

// finalDirectoryCodes are the failures of a user directory a new request does not repair.
func finalDirectoryCodes() []string {
	return []string{storageproxy.CodeOwnerMismatch, vfolder.CodeVFolderFailed}
}

// directoryChanges forgets the operations of the reset user directories and returns the history
// of the made and the reset ones.
func (r *ReplicaSessions) directoryChanges(ctx context.Context, tx pgx.Tx, made, reset []entity.UserDirectoryID) ([]history.StateChange, error) {
	if len(reset) > 0 {
		ids := make([]uuid.UUID, len(reset))
		for i, d := range reset {
			ids[i] = d.UUID()
		}
		if err := r.q.ForgetUserDirectoryOperations(ctx, tx, ids); err != nil {
			return nil, fmt.Errorf("forget the operations of the user directories: %w", err)
		}
	}
	var out []history.StateChange
	for _, d := range made {
		out = append(out, history.StateChange{Target: directoryTarget(d), To: vfolder.StateCreating})
	}
	for _, d := range reset {
		out = append(out, history.StateChange{
			Target: directoryTarget(d), From: vfolder.StateFailed, To: vfolder.StateCreating, Phase: vfolder.PhaseResetUserDirectory,
		})
	}
	return out, nil
}

func directoryTarget(id entity.UserDirectoryID) entity.RuntimeID {
	return entity.RuntimeID{Type: id.FieldType(), UUID: id.UUID()}
}

// slotRows are the parallel arrays of the slot rows of a kernel group.
type slotRows struct {
	ids        []uuid.UUID
	quantities []pgtype.Numeric
}

// slots returns the slot type ids and the quantities of a kernel group, in the order of the plan.
func (w replicaCreate) slots(g session.PlannedGroup) (slotRows, error) {
	out := slotRows{ids: make([]uuid.UUID, len(g.Resources)), quantities: make([]pgtype.Numeric, len(g.Resources))}
	for i, s := range g.Resources {
		out.ids[i] = w.c.slotTypes[s.SlotName].UUID()
		if err := out.quantities[i].Scan(s.Quantity); err != nil {
			return slotRows{}, fmt.Errorf("the quantity of %s is not a number: %w", s.SlotName, err)
		}
	}
	return out, nil
}

func (replicaCreate) Target(v entity.SessionID) entity.RuntimeID { return v.Runtime() }

func (w replicaCreate) CreatedIn(entity.SessionID) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.ProjectID.Runtime(), w.in.OwnerID.Runtime()}
}

func (replicaCreate) Preconditions() []row.Precondition { return nil }

// Record writes the first desired state and state of the session and of its kernels, with the
// worker as the actor.
func (w replicaCreate) Record(ctx context.Context, tx pgx.Tx, id entity.SessionID) error {
	if err := w.r.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: id.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredState(session.DesiredRunning),
	}); err != nil {
		return err
	}
	states := []history.StateChange{{Target: id.Runtime(), To: lifecycle.State(session.StatePending)}}
	for _, k := range *w.kernels {
		kid := entity.NewFieldID[entity.KernelKind](k)
		states = append(states, history.StateChange{Target: entity.RuntimeID{Type: kid.FieldType(), UUID: k}, To: lifecycle.State(session.KernelPending)})
	}
	states = append(states, *w.directories...)
	return w.r.history.Record(ctx, tx, history.Changes{States: states})
}

// ownedNetwork is the row.EntityCreator of the network of a session: the row in the state
// creating, its runtime object and its node, created in the project.
type ownedNetwork struct {
	r       *ReplicaSessions
	project entity.ProjectID
	name    string
	driver  string
}

func (o ownedNetwork) Insert(ctx context.Context, tx pgx.Tx) (entity.NetworkID, error) {
	id, err := o.r.q.InsertSessionNetwork(ctx, tx, sqlgen.InsertSessionNetworkParams{Name: o.name, Driver: o.driver, ProjectID: o.project})
	if err != nil {
		return id, fmt.Errorf("insert the network of the session: %w", err)
	}
	key := runtimeobject.ObjectKey{Kind: network.ObjectKind, ID: id.UUID().String()}
	if _, err := o.r.objects.Register(ctx, tx, key, id.Runtime()); err != nil {
		return id, err
	}
	return id, nil
}

func (o ownedNetwork) Record(ctx context.Context, tx pgx.Tx, id entity.NetworkID) error {
	return o.r.history.RecordState(ctx, tx, history.StateChange{Target: id.Runtime(), To: lifecycle.State(network.StateCreating)})
}

func (ownedNetwork) Target(id entity.NetworkID) entity.RuntimeID { return id.Runtime() }

func (o ownedNetwork) CreatedIn(entity.NetworkID) []entity.RuntimeID {
	return []entity.RuntimeID{o.project.Runtime()}
}

func (ownedNetwork) Preconditions() []row.Precondition { return nil }

func orEmpty(v []int32) []int32 {
	if v == nil {
		return []int32{}
	}
	return v
}

func deref(s *string, def string) string {
	if s == nil {
		return def
	}
	return *s
}

func optInt4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}
