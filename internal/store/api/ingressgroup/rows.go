package ingressgroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// groupRows is the ingress_groups table as the standard operations see it: standard.Rows and
// standard.BulkRows, standard.Immediate and standard.Edit.
type groupRows struct {
	s *Store
	// cleared receives the group that lost the default mark in one update. forUpdate sets it,
	// so the rows the Store shares hold none.
	cleared *[]entity.RuntimeID
}

// forUpdate returns the rows of one update.
func (r groupRows) forUpdate() groupRows {
	r.cleared = new([]entity.RuntimeID)
	return r
}

func (groupRows) Type() entity.Type { return ingressgroup.Type() }

func (groupRows) Ops() standard.Ops {
	return standard.Ops{
		Get: ingressgroup.GetOperation(), BulkGet: ingressgroup.BulkGetOperation(),
		Update: ingressgroup.UpdateOperation(), Purge: ingressgroup.PurgeOperation(),
	}
}

func (groupRows) ValidateIDs(op errcode.Operation, ids []ingressgroupid.IngressGroupID) error {
	return ingressgroup.ValidateBulkIDs(op, ids)
}

func (r groupRows) Read(ctx context.Context, tx pgx.Tx, id ingressgroupid.IngressGroupID, op errcode.Operation) (ingressgroup.IngressGroup, error) {
	got, err := r.s.q.GetIngressGroup(ctx, tx, id)
	if err != nil {
		return ingressgroup.IngressGroup{}, db.TranslateError(err, ingressgroup.Type(), op)
	}
	return toGroup(got), nil
}

func (r groupRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []ingressgroupid.IngressGroupID, op errcode.Operation) (map[ingressgroupid.IngressGroupID]ingressgroup.IngressGroup, error) {
	args := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		args[i] = id.UUID()
	}
	rows, err := r.s.q.GetIngressGroups(ctx, tx, args)
	if err != nil {
		return nil, db.TranslateError(err, ingressgroup.Type(), op)
	}
	out := make(map[ingressgroupid.IngressGroupID]ingressgroup.IngressGroup, len(rows))
	for _, got := range rows {
		out[got.ID] = toGroup(got)
	}
	return out, nil
}

// Lock reads the row under its lock, which a new frontend or ingress of the group waits for.
func (r groupRows) Lock(ctx context.Context, tx pgx.Tx, id ingressgroupid.IngressGroupID, op errcode.Operation) (ingressgroup.IngressGroup, error) {
	got, err := r.s.q.LockIngressGroup(ctx, tx, id)
	if err != nil {
		return ingressgroup.IngressGroup{}, db.TranslateError(err, ingressgroup.Type(), op)
	}
	return toGroup(sqlgen.IngressGroup(got)), nil
}

func (r groupRows) PurgeRow(id ingressgroupid.IngressGroupID) row.Purger {
	return purgeSpec{s: r.s, id: id}
}

func (groupRows) Updatable(ingressgroup.IngressGroup) error { return nil }

// UpdateRow starts a run of the write, which runs again after a deadlock, so it forgets the
// groups of an earlier run.
func (r groupRows) UpdateRow(id ingressgroupid.IngressGroupID, in ingressgroup.UpdateInput) row.Updater[ingressgroup.IngressGroup] {
	*r.cleared = nil
	return updateSpec{s: r.s, id: id, in: in, cleared: r.cleared}
}

// AuditTargets implements pipeline.AuditTargeter: the group that lost the default mark.
func (r groupRows) AuditTargets(ingressgroup.IngressGroup) []entity.RuntimeID {
	if r.cleared == nil {
		return nil
	}
	return *r.cleared
}
