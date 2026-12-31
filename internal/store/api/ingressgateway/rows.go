package ingressgatewaystore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgateway/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// ingressGatewayRows is the ingress gateways table as the standard operations see it: standard.Rows,
// standard.BulkRows, standard.Immediate and standard.Edit.
type ingressGatewayRows struct {
	s *Store
}

func (ingressGatewayRows) Type() entity.Type { return ingressgateway.Type() }

func (ingressGatewayRows) Ops() standard.Ops {
	return standard.Ops{
		Get: ingressgateway.GetOperation(), BulkGet: ingressgateway.BulkGetOperation(),
		Update: ingressgateway.UpdateOperation(), Purge: ingressgateway.PurgeOperation(),
	}
}

func (ingressGatewayRows) ValidateIDs(op errcode.Operation, ids []ingressgatewayid.IngressGatewayID) error {
	return ingressgateway.ValidateBulkIDs(op, ids)
}

func (r ingressGatewayRows) Read(ctx context.Context, tx pgx.Tx, id ingressgatewayid.IngressGatewayID, op errcode.Operation) (ingressgateway.IngressGateway, error) {
	got, err := r.s.q.GetIngressGateway(ctx, tx, id)
	if err != nil {
		return ingressgateway.IngressGateway{}, db.TranslateError(err, ingressgateway.Type(), op)
	}
	return r.s.withAuth(ctx, tx, toIngressGateway(got), op)
}

// Lock takes the lock of the ingress gateway group before that of the ingress gateway. The group of an
// ingress gateway does not change, so it is read with no lock.
func (r ingressGatewayRows) Lock(ctx context.Context, tx pgx.Tx, id ingressgatewayid.IngressGatewayID, op errcode.Operation) (ingressgateway.IngressGateway, error) {
	cur, err := r.Read(ctx, tx, id, op)
	if err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	if err := r.s.q.LockIngressGatewayGroupAgainstClaims(ctx, tx, cur.IngressGatewayGroupID); err != nil {
		return ingressgateway.IngressGateway{}, db.TranslateError(err, ingressgateway.Type(), op)
	}
	got, err := r.s.q.LockIngressGateway(ctx, tx, id)
	if err != nil {
		return ingressgateway.IngressGateway{}, db.TranslateError(err, ingressgateway.Type(), op)
	}
	return r.s.withAuth(ctx, tx, toIngressGateway(sqlgen.IngressGateway(got)), op)
}

func (r ingressGatewayRows) PurgeRow(id ingressgatewayid.IngressGatewayID) row.Purger {
	return purgeSpec{s: r.s, id: id}
}

func (ingressGatewayRows) Updatable(ingressgateway.IngressGateway) error { return nil }

func (r ingressGatewayRows) UpdateRow(id ingressgatewayid.IngressGatewayID, in ingressgateway.UpdateInput) row.Updater[ingressgateway.IngressGateway] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r ingressGatewayRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []ingressgatewayid.IngressGatewayID, op errcode.Operation) (map[ingressgatewayid.IngressGatewayID]ingressgateway.IngressGateway, error) {
	args := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		args[i] = id.UUID()
	}
	rows, err := r.s.q.GetIngressGateways(ctx, tx, args)
	if err != nil {
		return nil, db.TranslateError(err, ingressgateway.Type(), op)
	}
	out := make(map[ingressgatewayid.IngressGatewayID]ingressgateway.IngressGateway, len(rows))
	for _, got := range rows {
		out[got.ID] = toIngressGateway(got)
	}
	auths, err := r.s.auths(ctx, tx, args, op)
	if err != nil {
		return nil, err
	}
	for id, auth := range auths {
		v := out[id]
		v.Auth = &auth
		out[id] = v
	}
	return out, nil
}

// auths reads the settings of the Gateways of the authenticated ingress gateways among ids in one
// statement.
func (s *Store) auths(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, op errcode.Operation) (map[ingressgatewayid.IngressGatewayID]ingressgateway.AuthStatus, error) {
	rows, err := s.q.GetIngressGatewayAuths(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, ingressgateway.Type(), op)
	}
	out := make(map[ingressgatewayid.IngressGatewayID]ingressgateway.AuthStatus, len(rows))
	for _, got := range rows {
		out[got.ID] = ingressgateway.AuthStatus{State: ingressgateway.AuthState(got.State), Reason: got.FailureReason}
	}
	return out, nil
}

// withAuth is v with the settings of its Gateway.
func (s *Store) withAuth(ctx context.Context, tx pgx.Tx, v ingressgateway.IngressGateway, op errcode.Operation) (ingressgateway.IngressGateway, error) {
	auths, err := s.auths(ctx, tx, []uuid.UUID{v.ID.UUID()}, op)
	if err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	if auth, ok := auths[v.ID]; ok {
		v.Auth = &auth
	}
	return v, nil
}
