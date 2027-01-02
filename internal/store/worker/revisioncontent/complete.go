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
	// phaseComplete is the phase of the history rows of the completion.
	phaseComplete = "complete_content"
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

func (s *Store) complete(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	// No row is a revision that was removed or completed after it was listed.
	owners, err := s.q.LockDeploymentOfRevision(ctx, tx, id)
	if err != nil || len(owners) == 0 {
		return "", err
	}
	locked, err := s.q.LockIncompleteRevision(ctx, tx, id)
	if err != nil || len(locked) == 0 {
		return "", err
	}
	rev, err := s.q.GetRevisionToComplete(ctx, tx, id)
	if err != nil {
		return "", fmt.Errorf("read the revision: %w", err)
	}
	c, err := s.settle(ctx, tx, rev)
	if err != nil {
		return "", err
	}
	target := rev.DeploymentID.Runtime()
	state := lifecycle.State(rev.DeploymentState)
	if c.refusal != "" {
		return c.refusal, s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{{
			Target: target, State: state, Phase: phaseComplete, ErrorCode: codeInvalid,
			Message: fmt.Sprintf("revision %s: %s", id, c.refusal)}}})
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
		Target: target, From: state, To: state, Phase: phaseComplete,
		Message: fmt.Sprintf("revision %s: %s", id, strings.Join(c.omitted, "; "))})
}

// settle builds the values of the revision. A value that cannot be stored sets refusal.
func (s *Store) settle(ctx context.Context, tx pgx.Tx, rev sqlgen.GetRevisionToCompleteRow) (completion, error) {
	var c completion
	owner, ownerFound, err := db.Optional(s.q.GetOwner(ctx, tx, rev.OwnerID))
	if err != nil {
		return c, fmt.Errorf("read the owner: %w", err)
	}
	profiles, missing, err := s.readProfiles(ctx, tx, rev, ownerFound)
	if err != nil {
		return c, err
	}
	if missing != "" {
		c.omitted = append(c.omitted, missing)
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
	if c.values, err = deployment.CompleteRevision(draft, profiles); err != nil {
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

// readProfiles returns the profiles a replica of the deployment reads now. When a row they are
// read from is gone it returns none and the reason: no replica of such a deployment is made.
func (s *Store) readProfiles(ctx context.Context, tx pgx.Tx, rev sqlgen.GetRevisionToCompleteRow, ownerFound bool) ([]sessionvalues.Profile, string, error) {
	found, err := s.q.TargetsExist(ctx, tx, sqlgen.TargetsExistParams{ProjectID: rev.ProjectID, DomainID: rev.DomainID, ResourceGroupID: rev.ResourceGroupID})
	if err != nil {
		return nil, "", fmt.Errorf("read the targets of the profiles: %w", err)
	}
	if !ownerFound || !found.Bool {
		return nil, "no session profile is read: the owner, the project, the domain or the resource group of the deployment does not exist", nil
	}
	res, err := s.profiles.Read(ctx, tx, sessionprofile.Targets{Project: rev.ProjectID, User: rev.OwnerID, Domain: rev.DomainID, ResourceGroup: rev.ResourceGroupID})
	return res.Profiles, "", err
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
		read, err := s.holds(ctx, tx, owner, m.VFolderID, rbac.PermissionRead)
		if err != nil {
			return err
		}
		if !read {
			omit("the owner of the deployment may not read it")
			continue
		}
		if requested == vfolder.MountReadWrite {
			update, err := s.holds(ctx, tx, owner, m.VFolderID, rbac.PermissionUpdate)
			if err != nil {
				return err
			}
			if !update {
				omit("the owner of the deployment may not update it")
				continue
			}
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

// holds reports whether the user holds the bit on the vfolder, as the gate of the API server
// decides: a superadmin holds every bit and a monitor the READ.
func (s *Store) holds(ctx context.Context, tx pgx.Tx, owner mountOwner, folder entity.VFolderID, bit rbac.Permission) (bool, error) {
	if owner.role == user.RoleSuperadmin || (owner.role == user.RoleMonitor && bit == rbac.PermissionRead) {
		return true, nil
	}
	var held bool
	query := "SELECT " + readable.SQL(readable.Refs{ID: "$1::uuid", Type: "'vfolder'", User: "$2::uuid", Bit: "$3::smallint"})
	if err := tx.QueryRow(ctx, query, folder.UUID(), owner.id.UUID(), int16(bit)).Scan(&held); err != nil {
		return false, fmt.Errorf("read the permission of the owner: %w", err)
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
