package sessionprofilestore

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/sessionprofile/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

const emptyObject = `{}`

// createSpec is the row.EntityCreator of a session profile: the row and its node, created in
// the global scope, with the slots and the mounts of its kernel.
type createSpec struct {
	s  *Store
	in sessionprofile.CreateInput
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (sessionprofile.Profile, error) {
	in := c.in
	k := in.Kernel
	if err := c.s.checkReferences(ctx, tx, errcode.Create, references{image: k.ImageID, slots: k.Resources, mounts: k.Mounts}); err != nil {
		return sessionprofile.Profile{}, err
	}
	delimiters, err := delimitersJSON(in.InterpolationDelimiters)
	if err != nil {
		return sessionprofile.Profile{}, err
	}
	p := sqlgen.CreateSessionProfileParams{
		Name:                      in.Name,
		ContainerUid:              int4(in.ContainerUID),
		ContainerMainGid:          int4(in.ContainerMainGID),
		SupplementaryGids:         int32s(in.SupplementaryGIDs),
		UseSudo:                   boolean(in.UseSudo),
		ClusterMode:               text((*string)(in.ClusterMode)),
		InterpolationDelimiters:   delimiters,
		KernelImageID:             nullUUID(k.ImageID),
		KernelSharedMemory:        int8(k.SharedMemory),
		KernelEnviron:             environ(k.Environ),
		KernelStartupCommand:      text(k.StartupCommand),
		KernelBootstrapScript:     text(k.BootstrapScript),
		KernelBatchTimeoutSeconds: int4(k.BatchTimeoutSeconds),
	}
	id, err := c.s.q.CreateSessionProfile(ctx, tx, p)
	if err != nil {
		return sessionprofile.Profile{}, db.TranslateError(err, sessionprofile.Type(), errcode.Create)
	}
	child := childWriter{s: c.s, tx: tx, op: errcode.Create, id: id}
	if err := child.writeSlots(ctx, k.Resources); err != nil {
		return sessionprofile.Profile{}, err
	}
	if err := child.writeMounts(ctx, k.Mounts); err != nil {
		return sessionprofile.Profile{}, err
	}
	return c.s.rows.Read(ctx, tx, id, errcode.Create)
}

func (createSpec) Target(p sessionprofile.Profile) entity.RuntimeID { return p.ID.Runtime() }

func (c createSpec) CreatedIn(sessionprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. A list it is given replaces the
// stored list.
type updateSpec struct {
	s  *Store
	id entity.SessionProfileID
	in sessionprofile.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[sessionprofile.Profile], error) {
	if _, err := u.s.lock(ctx, tx, u.id, errcode.Update); err != nil {
		return row.Updated[sessionprofile.Profile]{}, err
	}
	in := u.in
	if err := u.s.checkUpdateReferences(ctx, tx, in); err != nil {
		return row.Updated[sessionprofile.Profile]{}, err
	}
	p := sqlgen.UpdateSessionProfileParams{ID: u.id, Name: text(in.Name)}
	p.SetContainerUid, p.ContainerUid = patched(in.ContainerUID, func(v int) pgtype.Int4 { return pgtype.Int4{Int32: int32(v), Valid: true} })
	p.SetContainerMainGid, p.ContainerMainGid = patched(in.ContainerMainGID, func(v int) pgtype.Int4 { return pgtype.Int4{Int32: int32(v), Valid: true} })
	p.SetUseSudo, p.UseSudo = patched(in.UseSudo, func(v bool) pgtype.Bool { return pgtype.Bool{Bool: v, Valid: true} })
	p.SetClusterMode, p.ClusterMode = patched(in.ClusterMode, func(v sessionprofile.ClusterMode) pgtype.Text { return pgtype.Text{String: string(v), Valid: true} })
	if in.SupplementaryGIDs != nil {
		p.SupplementaryGids = int32s(*in.SupplementaryGIDs)
	}
	if in.InterpolationDelimiters.IsSet() || in.InterpolationDelimiters.IsNull() {
		p.SetInterpolationDelimiters = true
		d, _ := in.InterpolationDelimiters.Get()
		raw, err := delimitersJSON(d)
		if err != nil {
			return row.Updated[sessionprofile.Profile]{}, err
		}
		p.InterpolationDelimiters = raw
	}
	var slots *[]sessionprofile.Slot
	var mounts *[]sessionprofile.Mount
	if k := in.Kernel; k != nil {
		p.SetKernelImageID, p.KernelImageID = patched(k.ImageID, func(v uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: v, Valid: true} })
		p.SetKernelSharedMemory, p.KernelSharedMemory = patched(k.SharedMemory, func(v int64) pgtype.Int8 { return pgtype.Int8{Int64: v, Valid: true} })
		p.SetKernelStartupCommand, p.KernelStartupCommand = patched(k.StartupCommand, func(v string) pgtype.Text { return pgtype.Text{String: v, Valid: true} })
		p.SetKernelBootstrapScript, p.KernelBootstrapScript = patched(k.BootstrapScript, func(v string) pgtype.Text { return pgtype.Text{String: v, Valid: true} })
		p.SetKernelBatchTimeoutSeconds, p.KernelBatchTimeoutSeconds = patched(k.BatchTimeoutSeconds, func(v int) pgtype.Int4 { return pgtype.Int4{Int32: int32(v), Valid: true} })
		if k.Environ != nil {
			p.KernelEnviron = environ(*k.Environ)
		}
		slots, mounts = k.Resources, k.Mounts
	}
	id, err := u.s.q.UpdateSessionProfile(ctx, tx, p)
	if err != nil {
		return row.Updated[sessionprofile.Profile]{}, db.TranslateError(err, sessionprofile.Type(), errcode.Update)
	}
	child := childWriter{s: u.s, tx: tx, op: errcode.Update, id: id}
	if slots != nil {
		if err := child.writeSlots(ctx, *slots); err != nil {
			return row.Updated[sessionprofile.Profile]{}, err
		}
	}
	if mounts != nil {
		if err := child.writeMounts(ctx, *mounts); err != nil {
			return row.Updated[sessionprofile.Profile]{}, err
		}
	}
	got, err := u.s.rows.Read(ctx, tx, id, errcode.Update)
	if err != nil {
		return row.Updated[sessionprofile.Profile]{}, err
	}
	return row.Updated[sessionprofile.Profile]{Value: got, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// patched turns a patch value into the pair of a set flag and a nullable column value: a
// value sets the column, null clears it, and an omitted value leaves it.
func patched[T, C any](v patch.Value[T], column func(T) C) (bool, C) {
	var zero C
	if x, ok := v.Get(); ok {
		return true, column(x)
	}
	return v.IsNull(), zero
}

// references are the image, the resource slots and the vfolders of a write.
type references struct {
	image  *uuid.UUID
	slots  []sessionprofile.Slot
	mounts []sessionprofile.Mount
}

// checkReferences answers invalid input for an image, a resource slot or a vfolder that does
// not exist. The foreign key of the image and the vfolder would reject them too, but with the
// message of a conflict.
func (s *Store) checkReferences(ctx context.Context, tx pgx.Tx, op errcode.Operation, refs references) error {
	if refs.image != nil {
		ok, err := s.q.ImageExists(ctx, tx, entity.NewID[entity.ImageKind](*refs.image))
		if err != nil {
			return db.TranslateError(err, sessionprofile.Type(), op)
		}
		if !ok {
			return sessionprofile.UnknownReference(op, "the image")
		}
	}
	if len(refs.slots) > 0 {
		names := make([]string, len(refs.slots))
		for i, v := range refs.slots {
			names[i] = v.SlotName
		}
		found, err := s.q.ExistingSlotNames(ctx, tx, names)
		if err != nil {
			return db.TranslateError(err, sessionprofile.Type(), op)
		}
		for _, n := range names {
			if !slices.Contains(found, n) {
				return sessionprofile.UnknownSlot(op, n)
			}
		}
	}
	return s.checkVFolders(ctx, tx, op, refs.mounts)
}

func (s *Store) checkVFolders(ctx context.Context, tx pgx.Tx, op errcode.Operation, mounts []sessionprofile.Mount) error {
	if len(mounts) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(mounts))
	for i, m := range mounts {
		ids[i] = m.VFolderID
	}
	found, err := s.q.ExistingVFolderIDs(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, sessionprofile.Type(), op)
	}
	have := make(map[uuid.UUID]bool, len(found))
	for _, id := range found {
		have[id.UUID()] = true
	}
	for _, id := range ids {
		if !have[id] {
			return sessionprofile.UnknownReference(op, "a vfolder of a mount")
		}
	}
	return nil
}

// childWriter replaces the rows of the kernel resources and the mounts of one profile in a
// transaction.
type childWriter struct {
	s  *Store
	tx pgx.Tx
	op errcode.Operation
	id entity.SessionProfileID
}

// writeSlots replaces the kernel resources of the profile.
func (w childWriter) writeSlots(ctx context.Context, slots []sessionprofile.Slot) error {
	if err := w.s.q.DeleteSessionProfileSlots(ctx, w.tx, w.id); err != nil {
		return db.TranslateError(err, sessionprofile.Type(), w.op)
	}
	if len(slots) == 0 {
		return nil
	}
	p := sqlgen.InsertSessionProfileSlotsParams{ID: w.id.UUID()}
	for _, v := range slots {
		p.SlotNames = append(p.SlotNames, v.SlotName)
		p.Quantities = append(p.Quantities, v.Quantity)
	}
	if _, err := w.s.q.InsertSessionProfileSlots(ctx, w.tx, p); err != nil {
		return db.TranslateError(err, sessionprofile.Type(), w.op)
	}
	return nil
}

// writeMounts replaces the mounts of the profile.
func (w childWriter) writeMounts(ctx context.Context, mounts []sessionprofile.Mount) error {
	if err := w.s.q.DeleteSessionProfileMounts(ctx, w.tx, w.id); err != nil {
		return db.TranslateError(err, sessionprofile.Type(), w.op)
	}
	if len(mounts) == 0 {
		return nil
	}
	p := sqlgen.InsertSessionProfileMountsParams{ID: w.id.UUID()}
	for _, m := range mounts {
		p.VfolderIds = append(p.VfolderIds, m.VFolderID)
		p.MountDestinations = append(p.MountDestinations, deref(m.MountDestination))
		p.Subpaths = append(p.Subpaths, deref(m.Subpath))
		perm := ""
		if m.MountPermission != nil {
			perm = string(*m.MountPermission)
		}
		p.MountPermissions = append(p.MountPermissions, perm)
	}
	if err := w.s.q.InsertSessionProfileMounts(ctx, w.tx, p); err != nil {
		return db.TranslateError(err, sessionprofile.Type(), w.op)
	}
	return nil
}

// purgeSpec is the row.Purger of a session profile.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.SessionProfileID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteSessionProfile(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, sessionprofile.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while a user, a project, a domain or a resource group names the profile.
type inUse struct {
	q  *sqlgen.Queries
	id entity.SessionProfileID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.SessionProfileInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, sessionprofile.Type(), errcode.Purge)
	}
	return used.Valid && used.Bool, nil
}

func (inUse) Err() error { return sessionprofile.PurgeBlocked() }

func delimitersJSON(ds []sessionprofile.Delimiter) ([]byte, error) {
	if ds == nil {
		return nil, nil
	}
	return json.Marshal(ds)
}

func environ(raw []byte) []byte {
	if raw == nil {
		return []byte(emptyObject)
	}
	return raw
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func boolean(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}

func int4(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

func int8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func nullUUID(v *uuid.UUID) uuid.NullUUID {
	if v == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *v, Valid: true}
}

func int32s(in []int) []int32 {
	out := make([]int32, len(in))
	for i, v := range in {
		out[i] = int32(v)
	}
	return out
}
