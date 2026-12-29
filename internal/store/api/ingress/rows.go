package ingressstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ingressRows is the ingresses table as the standard operations see it: standard.Rows and
// standard.BulkRows.
type ingressRows struct {
	s *Store
}

func (ingressRows) Type() entity.Type { return ingress.Type() }

func (ingressRows) Ops() standard.Ops {
	return standard.Ops{Get: ingress.GetOperation(), BulkGet: ingress.BulkGetOperation()}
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
