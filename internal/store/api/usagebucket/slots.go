package usagebucketstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

// slotRow is a row of a slot table with the name of its slot.
type slotRow struct {
	bucketID        uuid.UUID
	name            string
	usage, capacity string
}

// slotRows reads the slots of the buckets of the kind.
func (s *Store) slotRows(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]slotRow, error) {
	switch s.kind {
	case usagebucket.KindProject:
		rows, err := s.q.ListProjectUsageBucketSlots(ctx, tx, ids)
		out := make([]slotRow, len(rows))
		for i, r := range rows {
			out[i] = slotRow{r.UsageBucketID, r.SlotName, r.ResourceUsage, r.Capacity}
		}
		return out, err
	case usagebucket.KindUser:
		rows, err := s.q.ListUserUsageBucketSlots(ctx, tx, ids)
		out := make([]slotRow, len(rows))
		for i, r := range rows {
			out[i] = slotRow{r.UsageBucketID, r.SlotName, r.ResourceUsage, r.Capacity}
		}
		return out, err
	case usagebucket.KindDomain:
	}
	rows, err := s.q.ListDomainUsageBucketSlots(ctx, tx, ids)
	out := make([]slotRow, len(rows))
	for i, r := range rows {
		out[i] = slotRow{r.UsageBucketID, r.SlotName, r.ResourceUsage, r.Capacity}
	}
	return out, err
}
