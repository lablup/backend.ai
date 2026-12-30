package ingressgatewaygroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgatewaygroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// groupRows is the ingress_gateway_groups table as the standard operations see it: standard.Rows and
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

func (groupRows) Type() entity.Type { return ingressgatewaygroup.Type() }

func (groupRows) Ops() standard.Ops {
	return standard.Ops{
		Get: ingressgatewaygroup.GetOperation(), BulkGet: ingressgatewaygroup.BulkGetOperation(),
		Update: ingressgatewaygroup.UpdateOperation(), Purge: ingressgatewaygroup.PurgeOperation(),
	}
}

func (groupRows) ValidateIDs(op errcode.Operation, ids []ingressgatewaygroupid.IngressGatewayGroupID) error {
	return ingressgatewaygroup.ValidateBulkIDs(op, ids)
}

func (r groupRows) Read(ctx context.Context, tx pgx.Tx, id ingressgatewaygroupid.IngressGatewayGroupID, op errcode.Operation) (ingressgatewaygroup.IngressGatewayGroup, error) {
	got, err := r.s.q.GetIngressGatewayGroup(ctx, tx, id)
	if err != nil {
		return ingressgatewaygroup.IngressGatewayGroup{}, db.TranslateError(err, ingressgatewaygroup.Type(), op)
	}
	return toGroup(got), nil
}

func (r groupRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []ingressgatewaygroupid.IngressGatewayGroupID, op errcode.Operation) (map[ingressgatewaygroupid.IngressGatewayGroupID]ingressgatewaygroup.IngressGatewayGroup, error) {
	args := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		args[i] = id.UUID()
	}
	rows, err := r.s.q.GetIngressGatewayGroups(ctx, tx, args)
	if err != nil {
		return nil, db.TranslateError(err, ingressgatewaygroup.Type(), op)
	}
	out := make(map[ingressgatewaygroupid.IngressGatewayGroupID]ingressgatewaygroup.IngressGatewayGroup, len(rows))
	for _, got := range rows {
		out[got.ID] = toGroup(got)
	}
	return out, nil
}

// Lock reads the row under its lock, which a new frontend or ingress gateway of the group waits for.
func (r groupRows) Lock(ctx context.Context, tx pgx.Tx, id ingressgatewaygroupid.IngressGatewayGroupID, op errcode.Operation) (ingressgatewaygroup.IngressGatewayGroup, error) {
	got, err := r.s.q.LockIngressGatewayGroup(ctx, tx, id)
	if err != nil {
		return ingressgatewaygroup.IngressGatewayGroup{}, db.TranslateError(err, ingressgatewaygroup.Type(), op)
	}
	return toGroup(sqlgen.IngressGatewayGroup(got)), nil
}

func (r groupRows) PurgeRow(id ingressgatewaygroupid.IngressGatewayGroupID) row.Purger {
	return purgeSpec{s: r.s, id: id}
}

func (groupRows) Updatable(ingressgatewaygroup.IngressGatewayGroup) error { return nil }

// UpdateRow starts a run of the write, which runs again after a deadlock, so it forgets the
// groups of an earlier run.
func (r groupRows) UpdateRow(id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgatewaygroup.UpdateInput) row.Updater[ingressgatewaygroup.IngressGatewayGroup] {
	*r.cleared = nil
	return updateSpec{s: r.s, id: id, in: in, cleared: r.cleared}
}

// AuditTargets implements pipeline.AuditTargeter: the group that lost the default mark.
func (r groupRows) AuditTargets(ingressgatewaygroup.IngressGatewayGroup) []entity.RuntimeID {
	if r.cleared == nil {
		return nil
	}
	return *r.cleared
}
