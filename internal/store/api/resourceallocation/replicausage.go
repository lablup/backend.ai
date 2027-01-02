package resourceallocationstore

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/store/common/replicausage"
)

// addReplicas adds what the replicas without a session of the scope hold to the quantities of
// the sessions in by.
func (s *Store) addReplicas(ctx context.Context, tx pgx.Tx, by map[string]string, sc occupiedScope) error {
	var filter replicausage.Filter
	id := uuid.NullUUID{UUID: sc.id, Valid: true}
	switch sc.kind {
	case scopeUser:
		filter.Owner = id
	case scopeProject:
		filter.Project = id
	default:
		filter.Domain = id
	}
	if sc.group != nil {
		filter.ResourceGroup = uuid.NullUUID{UUID: sc.group.UUID(), Valid: true}
	}
	total, err := s.usage.Total(ctx, tx, filter)
	if err != nil {
		return err
	}
	for _, slot := range total.Slots {
		sum := new(big.Rat).Set(slot.Quantity)
		if old, ok := by[slot.Name]; ok {
			q, ok := new(big.Rat).SetString(old)
			if !ok {
				return fmt.Errorf("the quantity %q of %s is not a number", old, slot.Name)
			}
			sum.Add(sum, q)
		}
		by[slot.Name] = trimZeros(replicausage.Text(sum))
	}
	return nil
}

// trimZeros writes a decimal as trim_scale does.
func trimZeros(s string) string {
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}
