package deploymentstore

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/sessionprofile"
)

// completionRequest is a revision to complete and the targets its session profiles are read for.
type completionRequest struct {
	op      errcode.Operation
	nr      newRevision
	targets sessionprofile.Targets
}

// completeRevision merges into a revision the session profiles of the targets, whose User is
// the owner of the deployment (deployment.CompleteRevision). The mounts of the profiles are
// added only to a revision with none, after the gate passed the acting user for each;
// checkFolders then decides their permission with those of the request.
func (s *Store) completeRevision(ctx context.Context, tx pgx.Tx, req completionRequest) (newRevision, error) {
	typ, op, nr, targets := deployment.Type(), req.op, req.nr, req.targets
	profiles, err := s.profiles.Read(ctx, tx, targets)
	if err != nil {
		return nr, db.TranslateError(err, typ, op)
	}
	img, err := s.q.GetRevisionImage(ctx, tx, sqlgen.GetRevisionImageParams{Label: image.LabelServicePorts, ID: nr.v.image})
	if err != nil {
		return nr, db.TranslateError(err, typ, op)
	}
	unit, found, err := db.Optional(s.q.GetResourceGroupCudaShareUnit(ctx, tx, nr.group))
	if err != nil {
		return nr, db.TranslateError(err, typ, op)
	}
	draft := deployment.RevisionDraft{
		HasSlots: len(nr.v.slots) > 0, HasMounts: len(nr.in.Mounts) > 0, Environ: nr.v.environ, ResourceOpts: nr.v.opts,
		BootstrapScript: nr.v.bootstrap, Entrypoint: img.Entrypoint, Cmd: img.Cmd, ServicePorts: img.ServicePorts,
	}
	if found && unit.Valid {
		draft.CudaShareUnitMemory = unit.Int64
	}
	// A GPU of 0 a profile asks is gone after the conversion.
	if !draft.HasSlots {
		if err := s.checkRequestedGPU(ctx, tx, op, sessionvalues.Merge(profiles.Profiles).Slots); err != nil {
			return nr, err
		}
	}
	done, err := deployment.CompleteRevision(draft, profiles.Profiles)
	if err != nil {
		return nr, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("a session profile: " + err.Error())
	}
	nr.content = &done.Content
	nr.v.environ, nr.v.opts, nr.v.bootstrap = done.Environ, done.ResourceOpts, done.BootstrapScript
	if len(done.Slots) > 0 || done.CudaDevices > 0 {
		if nr.v.slots, err = s.profileSlots(ctx, tx, op, resourceopts.GPUInput{Slots: done.Slots, Devices: done.CudaDevices}); err != nil {
			return nr, err
		}
		nr.v.cudaDevices = done.CudaDevices
	}
	if len(done.Mounts) > 0 {
		if nr.in.Mounts, err = s.profileMounts(ctx, tx, op, done.Mounts); err != nil {
			return nr, err
		}
	}
	return nr, nil
}

// profileSlots finds the slot type of each converted slot of a profile. A slot without an
// enabled type and a required slot asked as 0 are refused.
func (s *Store) profileSlots(ctx context.Context, tx pgx.Tx, op errcode.Operation, gpu resourceopts.GPUInput) ([]deployment.SlotQuantity, error) {
	typ, slots := deployment.Type(), gpu.Slots
	required, err := s.q.ListRequiredSlotNames(ctx, tx)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	if why := resourceopts.RequiredSlotRefusal(required, slots, gpu.Devices); why != "" {
		return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("a session profile: " + why)
	}
	names := make([]string, len(slots))
	for i, sl := range slots {
		names[i] = sl.SlotName
	}
	known, err := s.q.ListResourceSlotTypesByName(ctx, tx, names)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	ids := make(map[string]entity.ResourceSlotTypeID, len(known))
	for _, k := range known {
		ids[k.SlotName] = k.ID
	}
	out := make([]deployment.SlotQuantity, 0, len(slots))
	seen := map[string]bool{}
	for _, sl := range slots {
		id, ok := ids[sl.SlotName]
		if !ok {
			return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg(fmt.Sprintf("a session profile: %q is not a resource slot", sl.SlotName))
		}
		if !seen[sl.SlotName] {
			seen[sl.SlotName] = true
			out = append(out, deployment.SlotQuantity{TypeID: id, SlotName: sl.SlotName, Quantity: sl.Quantity})
		}
	}
	return out, nil
}

// profileMounts are the mounts of a revision from those of a profile. A vfolder the acting user
// may not read, or update for a read write mount, and one that is not ready are refused by id.
func (s *Store) profileMounts(ctx context.Context, tx pgx.Tx, op errcode.Operation, mounts []sessionvalues.MountInput) ([]deployment.MountInput, error) {
	typ := deployment.Type()
	var read, update []entity.RuntimeID
	var ids []uuid.UUID
	for _, m := range mounts {
		if !slices.Contains(ids, m.VFolderID.UUID()) {
			ids = append(ids, m.VFolderID.UUID())
			read = append(read, m.VFolderID.Runtime())
		}
		if vfolder.RequestedMountPermission(m.Permission) == vfolder.MountReadWrite && !slices.Contains(update, m.VFolderID.Runtime()) {
			update = append(update, m.VFolderID.Runtime())
		}
	}
	if err := s.gateProfileFolders(ctx, tx, rbac.BulkOp{Operation: deployment.ReadVFolderOperation(op).Operation}, read); err != nil {
		return nil, err
	}
	if err := s.gateProfileFolders(ctx, tx, rbac.BulkOp{Operation: deployment.UpdateVFolderOperation(op).Operation}, update); err != nil {
		return nil, err
	}
	rows, err := s.q.ListReadyFolderNames(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	names := make(map[entity.VFolderID]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	for _, m := range mounts {
		if _, ok := names[m.VFolderID]; !ok {
			return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).
				WithMsg(fmt.Sprintf("vfolder %s of a session profile does not exist or is not ready", m.VFolderID))
		}
	}
	out, err := deployment.ProfileMounts(mounts, names)
	if err != nil {
		return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("a session profile: " + err.Error())
	}
	return out, nil
}

func (s *Store) gateProfileFolders(ctx context.Context, tx pgx.Tx, op rbac.BulkOp, folders []entity.RuntimeID) error {
	if len(folders) == 0 {
		return nil
	}
	decision, err := s.std.Pipeline.Gate.Bulk(ctx, tx, op, folders)
	if err != nil {
		return err
	}
	if len(decision.Denied) == 0 {
		return nil
	}
	return errcode.NewEntity(vfolder.Type(), op.CodeOperation, errcode.Forbidden).WithMsg(fmt.Sprintf(
		"vfolder %s of a session profile: the user may not %s it", decision.Denied[0].UUID, permissionVerb(op.Permission)))
}

func permissionVerb(p rbac.Permission) string {
	if p == rbac.PermissionUpdate {
		return "update"
	}
	return "read"
}

// contentColumns are the columns of the content of a revision. A nil content is that of a
// revision that is not complete.
type contentColumns struct {
	complete, useSudo bool
	uid, mainGID      *int32
	gids              []int32
	interpolation     []byte
	imageCommand      []string
	servicePorts      string
}

func columnsOf(c *deployment.RevisionContent) (contentColumns, error) {
	out := contentColumns{gids: []int32{}}
	if c == nil {
		return out, nil
	}
	out.complete, out.useSudo, out.uid, out.mainGID = true, c.UseSudo, c.UID, c.MainGID
	out.imageCommand, out.servicePorts = c.ImageCommand, c.ServicePorts
	out.gids = append(out.gids, c.SupplementaryGIDs...)
	if c.Interpolation != nil {
		raw, err := json.Marshal(c.Interpolation.Delimiters)
		if err != nil {
			return out, err
		}
		out.interpolation = raw
	}
	return out, nil
}
