package readable

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Grant asks which of the entities IDs of one type the user holds the permission bit on.
type Grant struct {
	Type entity.Type
	User entity.UserID
	Bit  rbac.Permission
	IDs  []uuid.UUID
}

// HeldIDs returns the ids of g.IDs the user holds the bit on, by the condition of SQL. It does
// not treat a superadmin or a monitor apart: the caller does.
func HeldIDs(ctx context.Context, tx pgx.Tx, g Grant) ([]uuid.UUID, error) {
	query := "SELECT x.id FROM unnest($1::uuid[]) AS x(id) WHERE " +
		SQL(Refs{ID: "x.id", Type: "$2::varchar", User: "$3::uuid", Bit: "$4::smallint"})
	rows, err := tx.Query(ctx, query, g.IDs, string(g.Type), g.User.UUID(), int16(g.Bit))
	if err != nil {
		return nil, fmt.Errorf("read the permissions of the user: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("read the permissions of the user: %w", err)
	}
	return ids, nil
}
