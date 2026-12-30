package entitysharestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/entityshare/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// fillNames sets TargetName of each share in one read, and one more for the targets that are
// ingresses. A target with no name, deleted or of a type with no name column keeps nil. The READ
// of the target is not decided: the gate of the share decides who sees the name.
func (s *Store) fillNames(ctx context.Context, tx pgx.Tx, shares []entityshare.EntityShare) error {
	if len(shares) == 0 {
		return nil
	}
	types := make([]string, len(shares))
	ids := make([]uuid.UUID, len(shares))
	for i, v := range shares {
		types[i], ids[i] = string(v.Target.Type), v.Target.UUID
	}
	rows, err := s.q.SelectTargetNames(ctx, tx, sqlgen.SelectTargetNamesParams{EntityTypes: types, EntityIds: ids})
	if err != nil {
		return db.TranslateError(err, entityshare.Type(), errcode.Read)
	}
	names := make(map[entity.RuntimeID]string, len(rows))
	for _, r := range rows {
		names[entity.RuntimeID{Type: entity.Type(r.EntityType), UUID: r.EntityID}] = r.Name
	}
	if err := s.ingressNames(ctx, tx, shares, names); err != nil {
		return err
	}
	for i := range shares {
		if n, ok := names[shares[i].Target]; ok {
			shares[i].TargetName = &n
		}
	}
	return nil
}

// ingressNames adds to names those of the ingresses the shares target.
func (s *Store) ingressNames(ctx context.Context, tx pgx.Tx, shares []entityshare.EntityShare, names map[entity.RuntimeID]string) error {
	typ := (ingress.Kind{}).Type()
	var ids []uuid.UUID
	for _, v := range shares {
		if v.Target.Type == typ {
			ids = append(ids, v.Target.UUID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.SelectIngressTargetNames(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, entityshare.Type(), errcode.Read)
	}
	for _, r := range rows {
		var app *string
		var port *int32
		if r.AppName.Valid {
			app = &r.AppName.String
		}
		if r.Port.Valid {
			port = &r.Port.Int32
		}
		names[entity.RuntimeID{Type: typ, UUID: r.ID}] = entityshare.IngressTargetName(r.TargetName, app, port)
	}
	return nil
}

// named returns v with TargetName set.
func (s *Store) named(ctx context.Context, tx pgx.Tx, v entityshare.EntityShare) (entityshare.EntityShare, error) {
	list := []entityshare.EntityShare{v}
	if err := s.fillNames(ctx, tx, list); err != nil {
		return entityshare.EntityShare{}, err
	}
	return list[0], nil
}

// namedPage reads the page of q and fills the names of its shares.
func (s *Store) namedPage(ctx context.Context, tx pgx.Tx, q search.Query) (query.Result[entityshare.EntityShare], error) {
	res, err := s.searcher.Global(ctx, tx, q)
	if err != nil {
		return res, err
	}
	if err := s.fillNames(ctx, tx, res.Items); err != nil {
		return query.Result[entityshare.EntityShare]{}, err
	}
	return res, nil
}
