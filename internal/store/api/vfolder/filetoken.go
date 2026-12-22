package vfolderstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolder/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// FileTarget decides the grant of a file token for the acting user and returns the volume the
// files of the vfolder are on. The permission on the vfolder is the UPDATE for a grant that
// changes files, with the READ besides it for a grant that also reads, and the READ for a grant
// that only reads. The storage policy of the requesting user, of the domain of the vfolder and
// of the projects of that domain the user is a member of, with their policies on the storage
// group of the volume, must hold the permission of each operation on the volume. This is the
// v1 path of main (`ensure_host_permission_allowed` with the domain of the vfolder) with no
// `allowed_vfolder_types` branch; the policy of each of the user, the project and the domain is
// a v2 extension. The policy of the owner of the vfolder is not read, and a project or a domain
// that is not ready counts for nothing. A vfolder that is not ready, is under a purge request,
// has no volume or is on a deleted volume is a conflict. It makes no external call and records
// no audit entry: the token is not stored.
func (s *Store) FileTarget(ctx context.Context, id entity.VFolderID, grant vfolder.FileGrant) (vfolder.FileTarget, error) {
	return pipeline.Read(ctx, s.std.Pipeline, fileTargetRead{s: s, id: id, grant: grant})
}

type fileTargetRead struct {
	s     *Store
	id    entity.VFolderID
	grant vfolder.FileGrant
}

func (r fileTargetRead) Requirement() rbac.Requirement {
	if r.grant.Writes() {
		return rbac.SingleRequirement{Op: vfolder.IssueFileTokenWriteOperation(), ID: r.id.Runtime()}
	}
	return rbac.SingleRequirement{Op: vfolder.IssueFileTokenReadOperation(), ID: r.id.Runtime()}
}

// References is the READ of the vfolder beside the UPDATE of a grant that reads and changes files.
func (r fileTargetRead) References() []rbac.Requirement {
	if r.grant.Writes() && r.grant.Reads() {
		return []rbac.Requirement{rbac.SingleRequirement{Op: vfolder.IssueFileTokenReadOperation(), ID: r.id.Runtime()}}
	}
	return nil
}

func (fileTargetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r fileTargetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (vfolder.FileTarget, error) {
	code := r.Requirement().Operation().CodeOperation
	got, err := r.s.q.GetFileTarget(ctx, tx, r.id)
	if err != nil {
		return vfolder.FileTarget{}, db.TranslateError(err, vfolder.Type(), code)
	}
	if err := vfolder.CheckFileAccessible(lifecycle.State(got.State), lifecycle.DesiredState(got.DesiredState), got.VolumeName); err != nil {
		return vfolder.FileTarget{}, err
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return vfolder.FileTarget{}, errcode.NewEntity(vfolder.Type(), code, errcode.Unauthorized).WithMsg("no acting user")
	}
	params := sqlgen.FileVolumeAllowsParams{ActorID: actor.ID, DomainID: got.DomainID}
	if got.StorageGroupID != nil {
		params.GroupID = uuid.NullUUID{UUID: got.StorageGroupID.UUID(), Valid: true}
	}
	for _, p := range r.grant.StoragePermissions() {
		params.Permission = p
		allowed, err := r.s.q.FileVolumeAllows(ctx, tx, params)
		if err != nil {
			return vfolder.FileTarget{}, db.TranslateError(err, vfolder.Type(), code)
		}
		if !allowed {
			return vfolder.FileTarget{}, vfolder.ErrFileVolumeForbidden()
		}
	}
	return vfolder.FileTarget{VFolderID: r.id, VolumeName: got.VolumeName, QuotaScopeID: got.QuotaScopeID, RelativePath: got.RelativePath}, nil
}
