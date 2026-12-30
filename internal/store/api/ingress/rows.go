package ingressstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingress/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// ingressRows is the ingresses table as the standard operations see it: standard.Rows,
// standard.BulkRows, standard.Immediate and standard.Edit.
type ingressRows struct {
	s *Store
}

func (ingressRows) Type() entity.Type { return ingress.Type() }

func (ingressRows) Ops() standard.Ops {
	return standard.Ops{
		Get: ingress.GetOperation(), BulkGet: ingress.BulkGetOperation(),
		Update: ingress.UpdateOperation(), Purge: ingress.PurgeOperation(),
	}
}

func (ingressRows) ValidateIDs(op errcode.Operation, ids []ingressid.IngressID) error {
	return ingress.ValidateBulkIDs(op, ids)
}

func (r ingressRows) Read(ctx context.Context, tx pgx.Tx, id ingressid.IngressID, op errcode.Operation) (ingress.Ingress, error) {
	got, err := r.s.q.GetIngress(ctx, tx, id)
	if err != nil {
		return ingress.Ingress{}, db.TranslateError(err, ingress.Type(), op)
	}
	return toIngress(got), nil
}

// Lock takes the lock of the ingress group before that of the ingress. The group of an
// ingress does not change, so it is read with no lock.
func (r ingressRows) Lock(ctx context.Context, tx pgx.Tx, id ingressid.IngressID, op errcode.Operation) (ingress.Ingress, error) {
	cur, err := r.Read(ctx, tx, id, op)
	if err != nil {
		return ingress.Ingress{}, err
	}
	if err := r.s.q.LockIngressGroupOfPurge(ctx, tx, cur.IngressGroupID); err != nil {
		return ingress.Ingress{}, db.TranslateError(err, ingress.Type(), op)
	}
	got, err := r.s.q.LockIngress(ctx, tx, id)
	if err != nil {
		return ingress.Ingress{}, db.TranslateError(err, ingress.Type(), op)
	}
	return toIngress(sqlgen.Ingress(got)), nil
}

func (r ingressRows) PurgeRow(id ingressid.IngressID) row.Purger {
	return purgeSpec{s: r.s, id: id}
}

func (ingressRows) Updatable(ingress.Ingress) error { return nil }

func (r ingressRows) UpdateRow(id ingressid.IngressID, in ingress.UpdateInput) row.Updater[ingress.Ingress] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r ingressRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []ingressid.IngressID, op errcode.Operation) (map[ingressid.IngressID]ingress.Ingress, error) {
	args := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		args[i] = id.UUID()
	}
	rows, err := r.s.q.GetIngresses(ctx, tx, args)
	if err != nil {
		return nil, db.TranslateError(err, ingress.Type(), op)
	}
	out := make(map[ingressid.IngressID]ingress.Ingress, len(rows))
	for _, got := range rows {
		out[got.ID] = toIngress(got)
	}
	return out, nil
}
