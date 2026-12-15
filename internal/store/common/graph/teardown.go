package graph

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// TeardownAll is Teardown for each entity of ids. An entity named twice is torn down once.
func (w *Writer) TeardownAll(ctx context.Context, tx pgx.Tx, ids []entity.RuntimeID) error {
	for _, id := range uniqueIDs(ids) {
		if err := w.Teardown(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}
