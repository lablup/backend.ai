package workerrevisioncontent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/readable"
	"github.com/lablup/backend.ai/internal/store/common/sessionprofile"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/revisioncontent/internal/sqlgen"
)

const (
	// phaseComplete and the id of the revision are the phase of its history rows, so each
	// revision keeps its own reason. StepBeginRollingBack of store/worker/deployment reads it.
	phaseComplete = "complete_content:"
	// codeInvalid is the error code of a revision whose values cannot be stored.
	codeInvalid = "revision_content_invalid"
	// ownerReady is the state of a user that may mount.
	ownerReady = "ready"
)

// completion is the values to write, what was left out and why the values cannot be stored.
type completion struct {
	values  deployment.Completion
	slots   []slotRow
	mounts  []deployment.MountInput
	omitted []string
	refusal string
}

type slotRow struct {
	typeID   uuid.UUID
	quantity string
}

// lock locks the deployment and then the revision and reads it. No row is a revision that was
// removed or completed after it was listed.
func (s *Store) lock(ctx context.Context, tx pgx.Tx, id uuid.UUID) (sqlgen.GetRevisionToCompleteRow, bool, error) {
	var rev sqlgen.GetRevisionToCompleteRow
	owners, err := s.q.LockDeploymentOfRevision(ctx, tx, id)
	if err != nil || len(owners) == 0 {
		return rev, false, err
	}
	locked, err := s.q.LockIncompleteRevision(ctx, tx, id)
	if err != nil || len(locked) == 0 {
		return rev, false, err
	}
	if rev, err = s.q.GetRevisionToComplete(ctx, tx, id); err != nil {
		return rev, false, fmt.Errorf("read the revision: %w", err)
	}
	return rev, true, nil
}

// refusal is why the values of a revision cannot be stored.
type refusal struct {
	revision uuid.UUID
	reason   string
}

// refuse records the failure of a revision read by lock.
func (s *Store) refuse(ctx context.Context, tx pgx.Tx, rev sqlgen.GetRevisionToCompleteRow, r refusal) error {
	return s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{{
		Target: rev.DeploymentID.Runtime(), State: lifecycle.State(rev.DeploymentState), ErrorCode: codeInvalid,
		Phase: phaseComplete + r.revision.String(), Message: fmt.Sprintf("revision %s: %s", r.revision, r.reason)}}})
}

func (s *Store) complete(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	rev, found, err := s.lock(ctx, tx, id)
	if err != nil || !found {
		return "", err
	}
	c, err := s.settle(ctx, tx, rev)
	if err != nil {
		return "", err
	}
	target := rev.DeploymentID.Runtime()
	state := lifecycle.State(rev.DeploymentState)
	if c.refusal != "" {
		return c.refusal, s.refuse(ctx, tx, rev, refusal{revision: id, reason: c.refusal})
	}
	if err := s.write(ctx, tx, id, c); err != nil {
		return "", err
	}
	if err := s.q.RestartDeployingClock(ctx, tx, sqlgen.RestartDeployingClockParams{ID: rev.DeploymentID, RevisionID: id}); err != nil {
		return "", fmt.Errorf("restart the deploying timeout: %w", err)
	}
	if len(c.omitted) == 0 {
		return "", nil
	}
	return "", s.history.RecordState(ctx, tx, history.StateChange{
		Target: target, From: state, To: state, Phase: phaseComplete + id.String(),
		Message: fmt.Sprintf("revision %s: %s", id, strings.Join(c.omitted, "; "))})
}

// settle builds the values of the revision. A value that cannot be stored sets refusal.
func (s *Store) settle(ctx context.Context, tx pgx.Tx, rev sqlgen.GetRevisionToCompleteRow) (completion, error) {
	var c completion
	owner, ownerFound, err := db.Optional(s.q.GetOwner(ctx, tx, rev.OwnerID))
	if err != nil {
		return c, fmt.Errorf("read the owner: %w", err)
	}
	read, err := s.readProfiles(ctx, tx, rev, ownerFound)
	if err != nil {
		return c, err
	}
	if read.missing != "" {
		c.omitted = append(c.omitted, read.missing)
	}
	draft := deployment.RevisionDraft{
		HasSlots: rev.HasSlots || rev.CudaDevices > 0, HasMounts: rev.HasMounts,
		Environ: rev.Environ, ResourceOpts: rev.ResourceOpts,
	}
	if rev.BootstrapScript.Valid {
		draft.BootstrapScript = &rev.BootstrapScript.String
	}
	if draft.CudaShareUnitMemory, _, err = db.Optional(s.q.GetCudaShareUnit(ctx, tx, rev.ResourceGroupID)); err != nil {
		return c, fmt.Errorf("read the resource group: %w", err)
	}
	if rev.ImageID != nil {
		img, found, err := db.Optional(s.q.GetImage(ctx, tx, sqlgen.GetImageParams{Label: image.LabelServicePorts, ID: *rev.ImageID}))
		if err != nil {
			return c, fmt.Errorf("read the image: %w", err)
		}
		if found {
			draft.Entrypoint, draft.Cmd, draft.ServicePorts = img.Entrypoint, img.Cmd, img.ServicePorts
		}
	}
	if c.values, err = deployment.CompleteRevision(draft, read.profiles); err != nil {
		c.refusal = err.Error()
		return c, nil
	}
	// A revision that has slots keeps its devices; the completion gives none then.
	c.values.CudaDevices = max(c.values.CudaDevices, rev.CudaDevices)
	if err := s.settleSlots(ctx, tx, &c); err != nil || c.refusal != "" {
		return c, err
	}
	active := ownerFound && owner.State == ownerReady && owner.DomainID == rev.DomainID
	return c, s.settleMounts(ctx, tx, &c, mountOwner{id: rev.OwnerID, role: user.Role(owner.Role), active: active})
}

// profileRead is the profiles of a deployment, or why none is read.
type profileRead struct {
	profiles []sessionvalues.Profile
	missing  string
}

// readProfiles returns the profiles a replica of the deployment reads now. When a row they are
// read from is gone it returns none and the reason: no replica of such a deployment is made.
func (s *Store) readProfiles(ctx context.Context, tx pgx.Tx, rev sqlgen.GetRevisionToCompleteRow, ownerFound bool) (profileRead, error) {
	found, err := s.q.TargetsExist(ctx, tx, sqlgen.TargetsExistParams{ProjectID: rev.ProjectID, DomainID: rev.DomainID, ResourceGroupID: rev.ResourceGroupID})
	if err != nil {
		return profileRead{}, fmt.Errorf("read the targets of the profiles: %w", err)
	}
	if !ownerFound || !found.Bool {
		return profileRead{missing: "no session profile is read: the owner, the project, the domain or the resource group of the deployment does not exist"}, nil
	}
	res, err := s.profiles.Read(ctx, tx, sessionprofile.Targets{Project: rev.ProjectID, User: rev.OwnerID, Domain: rev.DomainID, ResourceGroup: rev.ResourceGroupID})
	return profileRead{profiles: res.Profiles}, err
}

func (s *Store) settleSlots(ctx context.Context, tx pgx.Tx, c *completion) error {
	if len(c.values.Slots) == 0 {
		return nil
	}
	names := make([]string, len(c.values.Slots))
	for i, sl := range c.values.Slots {
		names[i] = sl.SlotName
	}
	rows, err := s.q.ListEnabledSlotTypes(ctx, tx, names)
	if err != nil {
		return fmt.Errorf("read the slot types: %w", err)
	}
	ids := make(map[string]uuid.UUID, len(rows))
	for _, r := range rows {
		ids[r.SlotName] = r.ID.UUID()
	}
	for _, sl := range c.values.Slots {
		id, ok := ids[sl.SlotName]
		if !ok {
			c.refusal = "resource slot " + sl.SlotName + " is not known"
			return nil
		}
		c.slots = append(c.slots, slotRow{typeID: id, quantity: sl.Quantity})
	}
	return nil
}

// mountOwner is the owner of a deployment as the mounts of the profiles are checked for.
type mountOwner struct {
	id     entity.UserID
	role   user.Role
	active bool
}

// settleMounts keeps the mounts of the profiles the owner may mount and names the others.
func (s *Store) settleMounts(ctx context.Context, tx pgx.Tx, c *completion, owner mountOwner) error {
	if len(c.values.Mounts) == 0 {
		return nil
	}
	folders := make([]entity.VFolderID, len(c.values.Mounts))
	ids := make([]uuid.UUID, len(c.values.Mounts))
	for i, m := range c.values.Mounts {
		folders[i], ids[i] = m.VFolderID, m.VFolderID.UUID()
	}
	live, err := s.q.ListLiveVFolders(ctx, tx, ids)
	if err != nil {
		return fmt.Errorf("read the vfolders of the profiles: %w", err)
	}
	names := make(map[entity.VFolderID]string, len(live))
	for _, f := range live {
		names[f.ID] = f.Name
	}
	access, err := s.mounts.Access(ctx, tx, owner.id, folders)
	if err != nil {
		return fmt.Errorf("read the mount access of the owner: %w", err)
	}
	readable, err := s.held(ctx, tx, readableGrant(owner, rbac.PermissionRead, ids))
	if err != nil {
		return err
	}
	updatable, err := s.held(ctx, tx, readableGrant(owner, rbac.PermissionUpdate, ids))
	if err != nil {
		return err
	}
	var kept []sessionvalues.MountInput
	for _, m := range c.values.Mounts {
		omit := func(reason string) {
			c.omitted = append(c.omitted, fmt.Sprintf("vfolder %s left out: %s", m.VFolderID, reason))
		}
		if _, ok := names[m.VFolderID]; !ok {
			omit("it does not exist")
			continue
		}
		if !owner.active {
			omit("the owner of the deployment is not a ready user of its domain")
			continue
		}
		requested := vfolder.RequestedMountPermission(m.Permission)
		if !readable[m.VFolderID] {
			omit("the owner of the deployment may not read it")
			continue
		}
		if requested == vfolder.MountReadWrite && !updatable[m.VFolderID] {
			omit("the owner of the deployment may not update it")
			continue
		}
		a := access[m.VFolderID]
		check := vfolder.MountAccess{
			Readable: true, PersonalOwner: a.PersonalOwner, Default: vfolder.MountPermission(a.DefaultPermission), StorageAllowed: a.StorageAllowed,
		}
		if a.Policy != nil {
			policy := vfolder.MountPermission(*a.Policy)
			check.Policy = &policy
		}
		if err := vfolder.CheckMount(errcode.Create, m.VFolderID, requested, check); err != nil {
			omit(err.Error())
			continue
		}
		permission := string(requested)
		m.Permission = &permission
		kept = append(kept, m)
	}
	mounts, err := deployment.ProfileMounts(kept, names)
	if err != nil {
		c.refusal = err.Error()
		return nil
	}
	c.mounts = mounts
	return nil
}

// ownerGrant is a permission bit asked for the owner on the vfolders ids.
type ownerGrant struct {
	owner mountOwner
	readable.Grant
}

func readableGrant(owner mountOwner, bit rbac.Permission, ids []uuid.UUID) ownerGrant {
	return ownerGrant{owner: owner, Grant: readable.Grant{Type: (entity.VFolderKind{}).Type(), User: owner.id, Bit: bit, IDs: ids}}
}

// held returns the vfolders of g the owner holds the bit on, as the gate of the API server
// decides: a superadmin holds every bit and a monitor the READ.
func (s *Store) held(ctx context.Context, tx pgx.Tx, g ownerGrant) (map[entity.VFolderID]bool, error) {
	ids := g.IDs
	if g.owner.role != user.RoleSuperadmin && (g.owner.role != user.RoleMonitor || g.Bit != rbac.PermissionRead) {
		var err error
		if ids, err = readable.HeldIDs(ctx, tx, g.Grant); err != nil {
			return nil, err
		}
	}
	held := make(map[entity.VFolderID]bool, len(ids))
	for _, id := range ids {
		held[entity.NewID[entity.VFolderKind](id)] = true
	}
	return held, nil
}

func (s *Store) write(ctx context.Context, tx pgx.Tx, id uuid.UUID, c completion) error {
	for _, sl := range c.slots {
		var quantity pgtype.Numeric
		if err := quantity.Scan(sl.quantity); err != nil {
			return fmt.Errorf("read the quantity of a slot: %w", err)
		}
		if err := s.q.InsertSlot(ctx, tx, sqlgen.InsertSlotParams{RevisionID: id, ResourceSlotTypeID: entity.NewID[entity.ResourceSlotTypeKind](sl.typeID), Quantity: quantity}); err != nil {
			return fmt.Errorf("write a slot: %w", err)
		}
	}
	for _, m := range c.mounts {
		folder := m.VFolderID
		if err := s.q.InsertMount(ctx, tx, sqlgen.InsertMountParams{
			RevisionID: id, VfolderID: &folder, MountDestination: optionalText(m.Destination),
			MountPermission: *m.Permission, Subpath: optionalText(m.Subpath)}); err != nil {
			return fmt.Errorf("write a mount: %w", err)
		}
	}
	v := c.values
	params := sqlgen.CompleteRevisionParams{
		ID: id, ContainerUid: optionalInt(v.Content.UID), ContainerMainGid: optionalInt(v.Content.MainGID),
		SupplementaryGids: append([]int32{}, v.Content.SupplementaryGIDs...), UseSudo: v.Content.UseSudo,
		ImageCommand: v.Content.ImageCommand, ImageServicePorts: v.Content.ServicePorts,
		Environ: v.Environ, ResourceOpts: v.ResourceOpts, BootstrapScript: optionalText(v.BootstrapScript),
		CudaDevices: v.CudaDevices,
	}
	if v.Content.Interpolation != nil {
		b, err := json.Marshal(v.Content.Interpolation.Delimiters)
		if err != nil {
			return err
		}
		params.InterpolationDelimiters = b
	}
	if err := s.q.CompleteRevision(ctx, tx, params); err != nil {
		return fmt.Errorf("write the content: %w", err)
	}
	return nil
}

func optionalText(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func optionalInt(p *int32) pgtype.Int4 {
	if p == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *p, Valid: true}
}
