package rbacstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/rbac/internal/sqlgen"
)

// Reader is the PermissionReader that reads the bits from the permission graph. Build it
// once with NewReader and share it.
//
// One query follows the path entity <- own - node <- govern - scope <- role <- user. Each
// path gives the permission bits of the role on the subject type, clipped by the cap of the
// govern edge; the paths of an entity are OR-ed. An own edge that came from a share
// (capped) counts only through a cap row of the bit on every field, only for the type of
// the entity itself, and only through the govern edge of the node onto itself. Only active
// roles count, and only permission rows that cover every field. A superadmin holds every
// bit on an entity that has a node and none on one that has not.
type Reader struct {
	q *sqlgen.Queries
}

// NewReader returns a Reader.
func NewReader() *Reader { return &Reader{q: sqlgen.New()} }

// Owned returns the bits the user holds on each entity of ids that has a node and
// grants a bit. An entity absent from the map holds none.
func (r *Reader) Owned(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return r.granted(ctx, tx, p, grantQuery{ids: ids})
}

// Governed returns the bits the user holds on entities of q.Type within each scope
// of q.Scopes that has a node and grants a bit. A scope absent from the map holds none.
func (r *Reader) Governed(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, q ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return r.granted(ctx, tx, p, grantQuery{ids: q.Scopes, subject: pgtype.Text{String: string(q.Type), Valid: true}})
}

// grantQuery is the ids to read and the subject type; an invalid subject is the type of each id.
type grantQuery struct {
	ids     []entity.RuntimeID
	subject pgtype.Text
}

func (r *Reader) granted(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, gq grantQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	ids := gq.ids
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	types := make([]string, len(ids))
	uuids := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		types[i] = string(id.Type)
		uuids[i] = id.UUID
	}
	rows, err := r.q.SelectGrantedBits(ctx, tx, sqlgen.SelectGrantedBitsParams{
		SubjectType: gq.subject,
		EntityTypes: types,
		EntityIds:   uuids,
		Superadmin:  p.Role == rbac.Superadmin,
		UserID:      p.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("read the granted bits: %w", err)
	}
	for _, row := range rows {
		if row.Granted == 0 {
			continue
		}
		out[entity.RuntimeID{Type: entity.Type(row.EntityType), UUID: row.EntityID}] = rbac.Permission(row.Granted)
	}
	return out, nil
}
