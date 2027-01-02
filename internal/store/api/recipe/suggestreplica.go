package recipestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
)

// replicaOwners are whose replicas are read.
type replicaOwners struct {
	user    entity.UserID
	project entity.ProjectID
	domain  entity.DomainID
}

// replicaUsage is what the replicas hold, as rows of the occupied quantities and session counts.
type replicaUsage struct {
	occupied []sqlgen.ListSuggestionOccupiedRow
	counts   []sqlgen.ListSuggestionSessionCountsRow
}

// suggestReplicas is what the replicas without a session of the owners hold
// (store/common/replicausage).
func (s *Store) suggestReplicas(ctx context.Context, tx pgx.Tx, owners replicaOwners) (replicaUsage, error) {
	var out replicaUsage
	for _, sc := range []struct {
		scope  string
		filter replicausage.Filter
	}{
		{scopeUser, replicausage.Filter{Owner: uuid.NullUUID{UUID: owners.user.UUID(), Valid: true}}},
		{scopeProject, replicausage.Filter{Project: uuid.NullUUID{UUID: owners.project.UUID(), Valid: true}}},
		{scopeDomain, replicausage.Filter{Domain: uuid.NullUUID{UUID: owners.domain.UUID(), Valid: true}}},
	} {
		groups, err := s.usage.Groups(ctx, tx, sc.filter)
		if err != nil {
			return out, err
		}
		for _, g := range groups {
			rg := entity.NewID[entity.ResourceGroupKind](g.ResourceGroup)
			out.counts = append(out.counts, sqlgen.ListSuggestionSessionCountsRow{Scope: sc.scope, ResourceGroupID: rg, Sessions: g.Replicas})
			for _, slot := range g.Slots {
				out.occupied = append(out.occupied, sqlgen.ListSuggestionOccupiedRow{
					Scope: sc.scope, ResourceGroupID: rg, SlotName: slot.Name, Quantity: replicausage.Text(slot.Quantity),
				})
			}
		}
	}
	return out, nil
}
