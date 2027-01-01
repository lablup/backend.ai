package vfoldermount

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/vfoldermount/internal/sqlgen"
)

// mountInSession is the permission of a storage policy that lets a user mount a vfolder in a
// session.
const mountInSession = "mount-in-session"

// Access is what decides how a user mounts one vfolder.
type Access struct {
	// PersonalOwner is whether the user owns the personal project of the vfolder.
	PersonalOwner bool
	// Policy is the permission of the mount policy of the user, nil when there is none.
	Policy *string
	// DefaultPermission is the default mount permission of the vfolder.
	DefaultPermission string
	// StorageAllowed is whether a storage policy lets the user mount the vfolder in a session.
	StorageAllowed bool
}

// VolumeRequest is an operation of a user on the volume of a vfolder.
type VolumeRequest struct {
	ActorID entity.UserID
	// DomainID is the domain of the vfolder.
	DomainID entity.DomainID
	// StorageGroupID is the group of the volume, nil for a vfolder with no volume.
	StorageGroupID *entity.StorageGroupID
	// Permission is the permission of a storage policy the operation needs.
	Permission string
}

// Reader reads what decides a mount. Build it with New.
type Reader struct{ q *sqlgen.Queries }

// New returns the Reader.
func New() *Reader { return &Reader{q: sqlgen.New()} }

// Access returns what decides how user mounts each of the folders, keyed by the vfolder. A
// vfolder that does not exist has no entry.
func (r *Reader) Access(ctx context.Context, tx pgx.Tx, user entity.UserID, folders []entity.VFolderID) (map[entity.VFolderID]Access, error) {
	ids := make([]uuid.UUID, len(folders))
	for i, f := range folders {
		ids[i] = f.UUID()
	}
	rows, err := r.q.ListMountRows(ctx, tx, sqlgen.ListMountRowsParams{UserID: &user, Ids: ids})
	if err != nil {
		return nil, err
	}
	// The vfolders of one domain and storage group share one decision of the storage policies.
	allowed := map[volume]bool{}
	out := make(map[entity.VFolderID]Access, len(rows))
	for _, row := range rows {
		key := volume{domain: row.DomainID}
		if row.StorageGroupID != nil {
			key.group, key.grouped = *row.StorageGroupID, true
		}
		ok, decided := allowed[key]
		if !decided {
			req := VolumeRequest{ActorID: user, DomainID: row.DomainID, StorageGroupID: row.StorageGroupID, Permission: mountInSession}
			if ok, err = r.VolumeAllows(ctx, tx, req); err != nil {
				return nil, err
			}
			allowed[key] = ok
		}
		a := Access{PersonalOwner: row.PersonalOwner, DefaultPermission: row.DefaultMountPermission, StorageAllowed: ok}
		if row.Policy.Valid {
			a.Policy = &row.Policy.String
		}
		out[row.ID] = a
	}
	return out, nil
}

// volume is the domain and the storage group a decision of the storage policies is for.
type volume struct {
	domain  entity.DomainID
	group   entity.StorageGroupID
	grouped bool
}

// VolumeAllows reports whether a storage policy holds the permission for an operation of the
// actor: the policy of the actor, of the domain of the vfolder and of the projects of that domain
// the actor is a member of, with their policies on the storage group of the volume. A project or a
// domain that is not ready counts for nothing, and the policy of the owner of the vfolder is not
// read.
func (r *Reader) VolumeAllows(ctx context.Context, tx pgx.Tx, req VolumeRequest) (bool, error) {
	params := sqlgen.VolumeAllowsParams{ActorID: req.ActorID, DomainID: req.DomainID, Permission: req.Permission}
	if req.StorageGroupID != nil {
		params.GroupID = uuid.NullUUID{UUID: req.StorageGroupID.UUID(), Valid: true}
	}
	return r.q.VolumeAllows(ctx, tx, params)
}
