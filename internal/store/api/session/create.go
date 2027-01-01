package sessionstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
)

// Create makes a session in a project: the row in the state pending with the desired state
// running, its kernel groups, kernels and requested allocations, the dependencies and the
// designated agents, the permission graph node owned and governed by the project and the user,
// and the first rows of the transition history. The gate asks the CREATE of the sessions in the
// scope of the project, and in the scope of the user when the request names another user.
// A request that names a name or a port for an app makes the ingresses of those apps with the
// session and needs the CREATE of an ingress in the project (BEP-1092).
// A limit of the running sessions is not checked here: the session waits in pending.
func (s *Store) Create(ctx context.Context, in session.CreateInput) (session.Session, error) {
	directories := new([]history.StateChange)
	out, err := pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in, directories: directories})
	if err != nil {
		return session.Session{}, err
	}
	s.std.Wakeup.Notify(session.Type())
	if in.NetworkID == nil && out.NetworkID != nil {
		s.std.Wakeup.Notify(network.Type())
	}
	if len(*directories) > 0 {
		s.std.Wakeup.Notify(vfolder.UserDirectoryType())
	}
	return out, nil
}

// createWrite is the write of Create. The audit entry names the session it made.
type createWrite struct {
	s  *Store
	in session.CreateInput
	// directories collects the user directories the write makes or resets.
	directories *[]history.StateChange
}

func (w createWrite) Requirement() rbac.Requirement {
	scopes := []entity.RuntimeID{w.in.ProjectID.Runtime()}
	if w.in.UserID != nil {
		scopes = append(scopes, w.in.UserID.Runtime())
	}
	return rbac.ScopeRequirement{Op: session.CreateOperation(), Scopes: scopes}
}

// References are the READ of the entities the request names, and the UPDATE of each vfolder it
// mounts read write. The pipeline decides them before the write, and a refusal is audited as a
// refusal.
func (w createWrite) References() []rbac.Requirement {
	refs := namedReferences(w.in)
	if st := w.in.Started; st != nil {
		refs = append(refs, reference{id: st.RecipeID.Runtime()})
	}
	out := make([]rbac.Requirement, len(refs))
	for i, ref := range refs {
		out[i] = rbac.SingleRequirement{Op: ref.operation(), ID: ref.id}
	}
	if w.in.OpensIngress() {
		out = append(out, rbac.ScopeRequirement{Op: session.CreateIngressOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}})
	}
	return out
}

// AlwaysReferenced are the READs of references every create asks, whatever the request: each
// kernel group has an image (CreateInput.Resolve refuses a group without one), which References
// asks when the request names it and checkProfileReferences when a session profile fills it in.
// `figure structure` reads this method, as it cannot read either of the two;
// TestCreateAsksTheAlwaysReferencedReads fails when this differs from what is asked.
func (createWrite) AlwaysReferenced() []rbac.SingleOp {
	return []rbac.SingleOp{session.ReferenceReadOperation(entity.ImageKind{}.Type())}
}

func (createWrite) AuditTargets(v session.Session) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (session.Session, error) {
	*w.directories = nil
	if err := w.in.Validate(); err != nil {
		return session.Session{}, err
	}
	var owner entity.UserID
	switch {
	case w.in.UserID != nil:
		owner = *w.in.UserID
	default:
		user, ok := requestctx.ActingUser(ctx)
		if !ok {
			return session.Session{}, errcode.NewEntity(session.Type(), errcode.Create, errcode.Unauthorized)
		}
		owner = user.ID
	}
	if err := w.s.lockStartRecipe(ctx, tx, w.in.Started); err != nil {
		return session.Session{}, err
	}
	c, err := w.s.settle(ctx, tx, w.in, owner)
	if err != nil {
		return session.Session{}, err
	}
	frontends, err := w.s.settleFrontends(ctx, tx, w.in, c)
	if err != nil {
		return session.Session{}, err
	}
	out, err := row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, c: c, kernels: new([]uuid.UUID), directories: w.directories})
	if err != nil {
		return session.Session{}, err
	}
	// After row.Create: an ingress refers to the node of its session.
	return out, w.s.writeFrontends(ctx, tx, out.ID, frontends)
}

// lockStartRecipe holds the recipe a create starts from and checks it again: it may have been
// deleted or purged after the input was settled from it. A revision added meanwhile changes
// nothing, as the create keeps the revision it was settled from.
func (s *Store) lockStartRecipe(ctx context.Context, tx pgx.Tx, st *recipeentity.Start) error {
	if st == nil {
		return nil
	}
	t := recipeentity.Kind{}.Type()
	deleted, err := s.q.LockStartRecipe(ctx, tx, sqlgen.LockStartRecipeParams{
		ID: st.RecipeID, RevisionID: *st.Source.RevisionID, ConfigurationID: *st.Source.ConfigurationID,
	})
	if err != nil {
		return db.TranslateError(err, t, errcode.Create)
	}
	if deleted.Valid {
		return errcode.NewEntity(t, errcode.Create, errcode.Conflict).WithMsg("the recipe is deleted")
	}
	return nil
}

// createSpec is the row.EntityCreator of a session. Record writes the first desired state and
// state (BEP-1095) with the creator as the actor, after the graph rows.
type createSpec struct {
	s  *Store
	in session.CreateInput
	c  created
	// kernels collects the ids of the kernels Insert makes, for the first history rows.
	kernels *[]uuid.UUID
	// directories collects the history rows of the user directories Insert makes or resets.
	directories *[]history.StateChange
}

func (sp createSpec) Insert(ctx context.Context, tx pgx.Tx) (session.Session, error) {
	op := errcode.Create
	p, c, q := sp.c.plan, sp.c, sp.s.q
	var interpolation []byte
	if p.Interpolation != nil {
		b, err := json.Marshal(p.Interpolation)
		if err != nil {
			return session.Session{}, err
		}
		interpolation = b
	}
	params := sqlgen.CreateSessionParams{
		Name: p.Name, SessionType: string(p.Kind), Tier: p.Tier, IsPreemptible: p.IsPreemptible, Priority: p.Priority,
		ClusterMode: string(p.ClusterMode), ClusterSize: p.ClusterSize, SessionGroupID: sp.in.SessionGroupID,
		ResourceGroupID: c.resourceGroup, ProjectID: c.projectID, UserID: &c.userID,
		NetworkType: pgtype.Text{String: string(c.networkType), Valid: true}, NetworkID: c.network,
		AgentSelectionPolicy: string(p.AgentSelectionPolicy), HandlerOptions: c.handler, Interpolation: interpolation,
		UseSudo: p.UseSudo, RecipeChangedFields: []string{}, IngressOnAppStart: sp.in.IngressOnAppStart(),
	}
	if st := sp.in.Started; st != nil {
		params.RecipeRevisionID, params.RecipeConfigurationID = st.Source.RevisionID, st.Source.ConfigurationID
		params.RecipeChangedFields = append(params.RecipeChangedFields, st.Source.ChangedFields...)
	}
	if c.ownsNetwork {
		n, err := sp.ownNetwork(ctx, tx)
		if err != nil {
			return session.Session{}, err
		}
		params.NetworkID = &n
	}
	if p.Tag != nil {
		params.Tag = pgtype.Text{String: *p.Tag, Valid: true}
	}
	if p.CallbackURL != nil {
		params.CallbackUrl = pgtype.Text{String: *p.CallbackURL, Valid: true}
	}
	if p.BatchTimeoutSec != nil {
		params.BatchTimeoutSec = pgtype.Int4{Int32: *p.BatchTimeoutSec, Valid: true}
	}
	if p.BatchStartsAt != nil {
		params.RequestedStartsAt = pgtype.Timestamptz{Time: *p.BatchStartsAt, Valid: true}
	}
	r, err := q.CreateSession(ctx, tx, params)
	if err != nil {
		return session.Session{}, db.TranslateError(err, session.Type(), op)
	}
	out, err := toSession(sqlgen.GetSessionRow(r))
	if err != nil {
		return session.Session{}, err
	}
	if c.ownsNetwork {
		if err := q.SetNetworkOwner(ctx, tx, sqlgen.SetNetworkOwnerParams{ID: *params.NetworkID, SessionID: &out.ID}); err != nil {
			return session.Session{}, db.TranslateError(err, session.Type(), op)
		}
	}
	if err := sp.insertGroups(ctx, tx, out.ID); err != nil {
		return session.Session{}, err
	}
	if err := sp.insertApps(ctx, tx, out.ID); err != nil {
		return session.Session{}, err
	}
	if err := sp.recordUserDirectories(ctx, tx, out.ID); err != nil {
		return session.Session{}, err
	}
	if len(sp.in.Dependencies) > 0 {
		ids := make([]uuid.UUID, len(sp.in.Dependencies))
		for i, d := range sp.in.Dependencies {
			ids[i] = d.UUID()
		}
		if err := q.CreateSessionDependencies(ctx, tx, sqlgen.CreateSessionDependenciesParams{SessionID: out.ID, DependsOn: uniqueUUIDs(ids)}); err != nil {
			return session.Session{}, db.TranslateError(err, session.Type(), op)
		}
	}
	if len(sp.in.AgentIDs) > 0 {
		ids := make([]uuid.UUID, len(sp.in.AgentIDs))
		for i, a := range sp.in.AgentIDs {
			ids[i] = a.UUID()
		}
		if err := q.CreateSessionAgentRelations(ctx, tx, sqlgen.CreateSessionAgentRelationsParams{SessionID: out.ID, AgentIds: uniqueUUIDs(ids)}); err != nil {
			return session.Session{}, db.TranslateError(err, session.Type(), op)
		}
	}
	return out, nil
}

// apps are the apps of the main kernel group of the plan.
func (c created) apps() []session.App {
	main := c.plan.MainGroup()
	var declared []session.App
	for _, p := range image.ServicePorts(c.images[main.ImageID].ServicePorts) {
		declared = append(declared, session.ImageApp(p.Name, p.Protocol, p.Port))
	}
	return session.Apps(main.PreopenPorts, declared)
}

// insertApps keeps the apps of the image of the main kernel group as it is now: a later change
// of the label or a purge of the image changes nothing of the session.
func (sp createSpec) insertApps(ctx context.Context, tx pgx.Tx, id entity.SessionID) error {
	params := sqlgen.CreateSessionAppsParams{SessionID: id}
	for _, a := range sp.c.apps() {
		params.Names = append(params.Names, a.Name)
		params.Protocols = append(params.Protocols, string(a.Protocol))
		params.Ports = append(params.Ports, a.Port)
	}
	if err := sp.s.q.CreateSessionApps(ctx, tx, params); err != nil {
		return db.TranslateError(err, session.Type(), errcode.Create)
	}
	return nil
}

// recordUserDirectories records the directory of the owner of the session in each `.local` vfolder
// of a project the session mounts (BEP-1100): a missing row as creating, and a failed row that a
// new request can change as creating again (`reset`). The observation of the earlier operation of a
// reset row is cleared, so the worker requests the next attempt. The rows go to the history in
// Record.
func (sp createSpec) recordUserDirectories(ctx context.Context, tx pgx.Tx, id entity.SessionID) error {
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Create) }
	q := sp.s.q
	made, err := q.RecordUserDirectories(ctx, tx, sqlgen.RecordUserDirectoriesParams{UserID: sp.c.userID.UUID(), SessionID: id})
	if err != nil {
		return wrap(err)
	}
	reset, err := q.ResetUserDirectories(ctx, tx, sqlgen.ResetUserDirectoriesParams{
		UserID: sp.c.userID.UUID(), FinalCodes: []string{storageproxy.CodeOwnerMismatch, vfolder.CodeVFolderFailed}, SessionID: id,
	})
	if err != nil {
		return wrap(err)
	}
	if len(reset) > 0 {
		ids := make([]uuid.UUID, 0, len(reset))
		for _, d := range reset {
			ids = append(ids, d.UUID())
		}
		if err := q.ForgetUserDirectoryOperations(ctx, tx, ids); err != nil {
			return wrap(err)
		}
	}
	for _, d := range made {
		*sp.directories = append(*sp.directories, history.StateChange{Target: directoryTarget(d), To: vfolder.StateCreating})
	}
	for _, d := range reset {
		*sp.directories = append(*sp.directories, history.StateChange{
			Target: directoryTarget(d), From: vfolder.StateFailed, To: vfolder.StateCreating, Phase: vfolder.PhaseResetUserDirectory,
		})
	}
	return nil
}

func directoryTarget(id entity.UserDirectoryID) entity.RuntimeID {
	return entity.RuntimeID{Type: id.FieldType(), UUID: id.UUID()}
}

// insertGroups writes the kernel groups of the plan with their environment, slots and mounts,
// the kernels and the requested allocation of each kernel. The cluster index starts at 1 in
// each role, as in main; the local rank starts at 0 over the session.
func (sp createSpec) insertGroups(ctx context.Context, tx pgx.Tx, id entity.SessionID) error {
	op := errcode.Create
	q := sp.s.q
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), op) }
	rank := int32(0)
	for _, g := range sp.c.plan.Groups {
		img := sp.c.images[g.ImageID]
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
		if sp.in.ChoosesImageCommand() {
			// The command is kept as the image has it now: a later scan changes nothing.
			p.RunsImageCommand, p.ImageCommand = true, session.ImageCommand(img.Entrypoint, img.Cmd)
			if p.ImageCommand == nil {
				return errcode.NewEntity(session.Type(), op, errcode.Conflict).
					WithMsg("the ENTRYPOINT and CMD of the image of kernel group " + g.Role + " are not saved: scan the image again")
			}
		}
		gid, err := q.CreateKernelGroup(ctx, tx, p)
		if err != nil {
			return wrap(err)
		}
		if len(g.Environ) > 0 {
			keys, values := make([]string, len(g.Environ)), make([]string, len(g.Environ))
			for i, e := range g.Environ {
				keys[i], values[i] = e.Key, e.Value
			}
			if err := q.CreateKernelGroupEnviron(ctx, tx, sqlgen.CreateKernelGroupEnvironParams{KernelGroupID: gid, Keys: keys, Values: values}); err != nil {
				return wrap(err)
			}
		}
		sl, err := sp.slots(g)
		if err != nil {
			return err
		}
		slotIDs, quantities := sl.ids, sl.quantities
		if err := q.CreateKernelGroupResourceSlots(ctx, tx, sqlgen.CreateKernelGroupResourceSlotsParams{KernelGroupID: gid, SlotTypeIds: slotIDs, Quantities: quantities}); err != nil {
			return wrap(err)
		}
		if len(g.Mounts) > 0 {
			m := sqlgen.CreateKernelGroupVFolderMountsParams{KernelGroupID: gid}
			for _, mt := range g.Mounts {
				m.VfolderIds = append(m.VfolderIds, mt.VFolderID.UUID())
				m.Subpaths = append(m.Subpaths, deref(mt.Subpath, ""))
				m.Destinations = append(m.Destinations, mt.Destination())
				m.Permissions = append(m.Permissions, string(vfolder.RequestedMountPermission(mt.Permission)))
			}
			if err := q.CreateKernelGroupVFolderMounts(ctx, tx, m); err != nil {
				return wrap(err)
			}
		}
		for idx := range g.ReplicaCount {
			kid, err := q.CreateKernel(ctx, tx, sqlgen.CreateKernelParams{
				SessionID: id, KernelGroupID: gid, ClusterIdx: idx + 1, LocalRank: rank,
				ClusterHostname: fmt.Sprintf("%s%d", g.Role, idx+1), SupplementaryGids: orEmpty(sp.c.plan.SupplementaryGIDs),
				Uid: optInt4(sp.c.plan.UID), MainGid: optInt4(sp.c.plan.MainGID),
			})
			if err != nil {
				return wrap(err)
			}
			*sp.kernels = append(*sp.kernels, kid)
			rank++
			if err := q.CreateResourceAllocations(ctx, tx, sqlgen.CreateResourceAllocationsParams{KernelID: kid, SlotTypeIds: slotIDs, Quantities: quantities}); err != nil {
				return wrap(err)
			}
		}
	}
	return nil
}

// slots returns the slot type ids and the quantities of a kernel group, in the order of the
// request.
func (sp createSpec) slots(g session.PlannedGroup) (slotRows, error) {
	ids := make([]uuid.UUID, len(g.Resources))
	quantities := make([]pgtype.Numeric, len(g.Resources))
	for i, r := range g.Resources {
		ids[i] = sp.c.slotTypes[r.SlotName].UUID()
		if err := quantities[i].Scan(r.Quantity); err != nil {
			return slotRows{}, errcode.NewEntity(session.Type(), errcode.Create, errcode.InvalidInput).
				WithMsg("the quantity of " + r.SlotName + " is not a number")
		}
	}
	return slotRows{ids: ids, quantities: quantities}, nil
}

// slotRows are the parallel arrays of the slot rows of a kernel group.
type slotRows struct {
	ids        []uuid.UUID
	quantities []pgtype.Numeric
}

func (createSpec) Target(v session.Session) entity.RuntimeID { return v.ID.Runtime() }

func (sp createSpec) CreatedIn(session.Session) []entity.RuntimeID {
	return []entity.RuntimeID{sp.c.projectID.Runtime(), sp.c.userID.Runtime()}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

func (sp createSpec) Record(ctx context.Context, tx pgx.Tx, v session.Session) error {
	if err := sp.s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: v.ID.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredState(v.DesiredState),
	}); err != nil {
		return err
	}
	states := []history.StateChange{{Target: v.ID.Runtime(), To: lifecycle.State(v.State)}}
	for _, k := range *sp.kernels {
		id := entity.NewFieldID[entity.KernelKind](k)
		states = append(states, history.StateChange{Target: entity.RuntimeID{Type: id.FieldType(), UUID: k}, To: lifecycle.State("pending")})
	}
	states = append(states, *sp.directories...)
	return sp.s.history.Record(ctx, tx, history.Changes{States: states})
}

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

// networkNamePrefix starts the name of the network a session owns.
const networkNamePrefix = "session-"

// ownNetwork makes the network of a volatile session of more than one kernel, in the project of
// the session. The worker creates its Service like that of any network, and requests its purge
// when the session ends. The network is not counted against the network limit of the project.
func (sp createSpec) ownNetwork(ctx context.Context, tx pgx.Tx) (entity.NetworkID, error) {
	return row.Create(ctx, sp.s.graph, tx, ownedNetwork{s: sp.s, project: sp.c.projectID, driver: sp.c.networkDriver, name: networkNamePrefix + sp.c.plan.Name})
}

// ownedNetwork is the row.EntityCreator of the network of a session: the row in the state
// creating, its runtime object and its node, created in the project, with the default network
// driver of the resource group of the session.
type ownedNetwork struct {
	s       *Store
	project entity.ProjectID
	driver  string
	name    string
}

func (o ownedNetwork) Insert(ctx context.Context, tx pgx.Tx) (entity.NetworkID, error) {
	id, err := o.s.q.InsertSessionNetwork(ctx, tx, sqlgen.InsertSessionNetworkParams{Name: o.name, Driver: o.driver, ProjectID: o.project})
	if err != nil {
		return id, db.TranslateError(err, session.Type(), errcode.Create)
	}
	key := runtimeobject.ObjectKey{Kind: network.ObjectKind, ID: id.UUID().String()}
	if _, err := o.s.objects.Register(ctx, tx, key, id.Runtime()); err != nil {
		return id, err
	}
	return id, nil
}

func (o ownedNetwork) Record(ctx context.Context, tx pgx.Tx, id entity.NetworkID) error {
	return o.s.history.RecordState(ctx, tx, history.StateChange{Target: id.Runtime(), To: lifecycle.State(network.StateCreating)})
}

func (ownedNetwork) Target(id entity.NetworkID) entity.RuntimeID { return id.Runtime() }

func (o ownedNetwork) CreatedIn(entity.NetworkID) []entity.RuntimeID {
	return []entity.RuntimeID{o.project.Runtime()}
}

func (ownedNetwork) Preconditions() []row.Precondition { return nil }
