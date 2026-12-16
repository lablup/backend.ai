package vfolderstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// FileTarget decides op, the READ or the UPDATE of the vfolder, for the acting user and returns
// the volume the files of the vfolder are on. A vfolder that is not ready, is under a purge
// request or has no volume is a conflict. It makes no external call and records no audit
// entry: the token is not stored.
func (s *Store) FileTarget(ctx context.Context, id entity.VFolderID, op rbac.SingleOp) (vfolder.FileTarget, error) {
	return pipeline.Read(ctx, s.std.Pipeline, fileTargetRead{s: s, id: id, op: op})
}

type fileTargetRead struct {
	s  *Store
	id entity.VFolderID
	op rbac.SingleOp
}

func (r fileTargetRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: r.op, ID: r.id.Runtime()}
}

func (fileTargetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r fileTargetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (vfolder.FileTarget, error) {
	got, err := r.s.q.GetFileTarget(ctx, tx, r.id)
	if err != nil {
		return vfolder.FileTarget{}, db.TranslateError(err, vfolder.Type(), r.op.CodeOperation)
	}
	if err := vfolder.CheckFileAccessible(lifecycle.State(got.State), lifecycle.DesiredState(got.DesiredState), got.VolumeName); err != nil {
		return vfolder.FileTarget{}, err
	}
	return vfolder.FileTarget{VFolderID: r.id, VolumeName: got.VolumeName, QuotaScopeID: got.QuotaScopeID}, nil
}
