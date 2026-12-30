package ingressfrontendstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// GetIngress reads one ingress and its frontends with the READ of the ingress. It reads from the
// primary and records no audit entry. An ingress whose deletion is wanted is read like another.
func (s *Store) GetIngress(ctx context.Context, id ingress.IngressID) (ingressfrontend.Ingress, error) {
	return standard.Get(ctx, standard.Env{Pipeline: s.env}, ingressRows{s: s}, id)
}

// BulkGetIngresses reads each ingress of ids. One the acting user cannot read or that does not
// exist is in Failed.
func (s *Store) BulkGetIngresses(ctx context.Context, ids []ingress.IngressID) (query.Partial[ingress.IngressID, ingressfrontend.Ingress], error) {
	return standard.BulkGet(ctx, standard.Env{Pipeline: s.env}, ingressRows{s: s}, ids)
}

// ingressRows is the ingresses as the standard operations see them: standard.BulkRows.
type ingressRows struct {
	s *Store
}

func (ingressRows) Type() entity.Type { return ingress.Kind{}.Type() }

func (ingressRows) Ops() standard.Ops {
	return standard.Ops{Get: ingressfrontend.GetIngressOperation(), BulkGet: ingressfrontend.BulkGetIngressOperation()}
}

func (ingressRows) ValidateIDs(op errcode.Operation, ids []ingress.IngressID) error {
	return ingressfrontend.ValidateBulkIngressIDs(op, ids)
}

func (r ingressRows) Read(ctx context.Context, tx pgx.Tx, id ingress.IngressID, op errcode.Operation) (ingressfrontend.Ingress, error) {
	got, err := r.ReadMany(ctx, tx, []ingress.IngressID{id}, op)
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	out, ok := got[id]
	if !ok {
		return ingressfrontend.Ingress{}, errcode.NewEntity(ingress.Kind{}.Type(), op, errcode.NotFound)
	}
	return out, nil
}

// ReadMany reads the ingresses of ids and their frontends in three statements.
func (r ingressRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []ingress.IngressID, op errcode.Operation) (map[ingress.IngressID]ingressfrontend.Ingress, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListIngressesByID(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, ingress.Kind{}.Type(), op)
	}
	out := make(map[ingress.IngressID]ingressfrontend.Ingress, len(rows))
	for _, row := range rows {
		v := ingressfrontend.Ingress{
			ID:      row.IngressID,
			Target:  entity.RuntimeID{Type: entity.Type(row.EntityType), UUID: row.EntityID},
			AppName: textOf(row.AppName), Frontends: []ingressfrontend.FrontendInfo{},
		}
		if row.TargetPort.Valid {
			v.TargetPort = new(int(row.TargetPort.Int32))
		}
		out[v.ID] = v
	}
	frontends, err := r.frontends(ctx, tx, raw)
	if err != nil {
		return nil, err
	}
	for _, f := range frontends {
		v := out[f.IngressID]
		v.Frontends = append(v.Frontends, f)
		out[f.IngressID] = v
	}
	return out, nil
}

// frontends reads the frontends of the ingresses, the newest first.
func (r ingressRows) frontends(ctx context.Context, tx pgx.Tx, ingresses []uuid.UUID) ([]ingressfrontend.FrontendInfo, error) {
	typ := ingress.Kind{}.Type()
	ids, err := r.s.q.ListFrontendIDsOfIngresses(ctx, tx, ingresses)
	if err != nil {
		return nil, db.TranslateError(err, typ, errcode.Read)
	}
	items, err := r.s.byID(ctx, tx, typ, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[ingressfrontendid.FrontendID]ingressfrontend.FrontendInfo, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	out := make([]ingressfrontend.FrontendInfo, 0, len(ids))
	for _, id := range ids {
		if item, ok := byID[id]; ok {
			out = append(out, item)
		}
	}
	return out, nil
}
