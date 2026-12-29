package ingressgroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// groupRows is the ingress_groups table as the standard operations see it: standard.Rows and
// standard.BulkRows.
type groupRows struct {
	s *Store
}

func (groupRows) Type() entity.Type { return ingressgroup.Type() }

func (groupRows) Ops() standard.Ops {
	return standard.Ops{Get: ingressgroup.GetOperation(), BulkGet: ingressgroup.BulkGetOperation()}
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
