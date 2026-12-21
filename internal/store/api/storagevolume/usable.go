package storagevolumestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// BulkGetUsable reads each volume of ids that the acting user may use: the volumes
// MyPermissions lists (a storage policy of the user, a project or the domain for every volume,
// or an assignment for the storage group of the volume). A volume the user may not use, one
// that is not ready and one that does not exist are in Failed. A superadmin and a monitor read
// every volume, a deleted one too. The list is read from the standby and the decision here from
// the primary. The gate is the READ of the acting user on the user entity itself. A read
// records no audit entry.
func (s *Store) BulkGetUsable(ctx context.Context, ids []entity.StorageVolumeID) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	var none query.Partial[entity.StorageVolumeID, storagevolume.Volume]
	if err := storagevolume.ValidateBulkIDs(errcode.Read, ids); err != nil {
		return none, err
	}
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(storagevolume.Type(), errcode.Read, errcode.Unauthorized)
	}
	return pipeline.Read(ctx, s.std.Pipeline, usableRead{s: s, acting: acting, ids: ids})
}

type usableRead struct {
	s      *Store
	acting requestctx.ActorUser
	ids    []entity.StorageVolumeID
}

func (r usableRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: user.GetOperation(), ID: r.acting.ID.Runtime()}
}

func (usableRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r usableRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Partial[entity.StorageVolumeID, storagevolume.Volume], error) {
	var out query.Partial[entity.StorageVolumeID, storagevolume.Volume]
	usable := map[entity.StorageVolumeID]bool{}
	all := r.acting.Role == rbac.Superadmin || r.acting.Role == rbac.Monitor
	if !all {
		mine, err := r.s.myPermissions(ctx, tx, r.acting, uuids(r.ids))
		if err != nil {
			return out, err
		}
		for _, m := range mine {
			usable[m.VolumeID] = true
		}
	}
	eqs := make([]search.Cond, len(r.ids))
	for i, id := range r.ids {
		eqs[i] = search.Eq(schema.StorageVolumesID, id)
	}
	n := len(r.ids)
	res, err := r.s.searcher.Global(ctx, tx, search.Query{
		Where: search.Or(eqs...), Page: query.Page{Limit: &n}, Columns: volumeColumns(), Skip: query.Skip{Total: true},
	})
	if err != nil {
		return out, err
	}
	found := make(map[entity.StorageVolumeID]storagevolume.Volume, len(res.Items))
	for _, v := range res.Items {
		found[v.ID] = v
	}
	for _, id := range r.ids {
		switch v, ok := found[id]; {
		case !ok:
			out.Failed = append(out.Failed, query.Failure[entity.StorageVolumeID]{ID: id, Err: errcode.NewEntity(storagevolume.Type(), errcode.Read, errcode.NotFound)})
		case !all && !usable[id]:
			out.Failed = append(out.Failed, query.Failure[entity.StorageVolumeID]{ID: id, Err: errcode.NewEntity(storagevolume.Type(), errcode.Read, errcode.Forbidden)})
		default:
			out.Successes = append(out.Successes, v)
		}
	}
	return out, nil
}

func uuids(ids []entity.StorageVolumeID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
