package storagevolumestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagevolume/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// MyPermissions lists the ready volumes the acting user has a storage policy for, with the
// permissions of the policies: the union of the policies assigned to the user, to the projects
// the user is in and to the domain, for the storage group of the volume, and of the policy the
// user, the projects and the domain hold for every volume. The gate is the READ of the acting
// user on the user entity itself. It reads from the standby when the standby replayed the
// write positions of the request and records no audit entry.
func (s *Store) MyPermissions(ctx context.Context) ([]storagevolume.MyPermission, error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return nil, errcode.NewEntity(storagevolume.Type(), errcode.Read, errcode.Unauthorized)
	}
	return pipeline.Read(ctx, s.std.Pipeline, myPermissionsRead{s: s, acting: acting})
}

type myPermissionsRead struct {
	s      *Store
	acting requestctx.ActorUser
}

func (r myPermissionsRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: user.GetOperation(), ID: r.acting.ID.Runtime()}
}

func (myPermissionsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r myPermissionsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]storagevolume.MyPermission, error) {
	return r.s.myPermissions(ctx, tx, r.acting, nil)
}

// myPermissions is the one statement that decides which volumes a user may use: MyPermissions
// lists its rows and BulkGetUsable reads the names of the volumes in them. ids narrows the
// statement to those volumes; nil lists every volume.
func (s *Store) myPermissions(ctx context.Context, tx pgx.Tx, acting requestctx.ActorUser, ids []uuid.UUID) ([]storagevolume.MyPermission, error) {
	rows, err := s.q.ListMyStorageVolumePermissions(ctx, tx, sqlgen.ListMyStorageVolumePermissionsParams{
		UserID: acting.ID.UUID(), DomainID: acting.DomainID, VolumeIds: ids,
	})
	if err != nil {
		return nil, db.TranslateError(err, storagevolume.Type(), errcode.Read)
	}
	out := make([]storagevolume.MyPermission, len(rows))
	for i, row := range rows {
		perms := make([]storagevolume.Permission, len(row.Permissions))
		for j, p := range row.Permissions {
			perms[j] = storagevolume.Permission(p)
		}
		out[i] = storagevolume.MyPermission{VolumeID: row.ID, Name: row.Name, Permissions: perms}
	}
	return out, nil
}
