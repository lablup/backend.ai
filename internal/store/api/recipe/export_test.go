package recipestore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[recipe.OrderField]) { return s.spec, s.orders }

// NewFilters exposes the filter declaration to the tests.
func NewFilters() search.FilterSpec[recipe.Filter] { return newFilters() }

// RevisionSpecOf exposes the search Spec and the order map of the revision search.
func RevisionSpecOf(s *Store) (*search.Spec, search.OrderMap[recipe.RevisionOrderField]) {
	return s.revisionSpec, s.revisionOrders
}

// ReplicaOwners are whose replicas ReplicasOf reads.
type ReplicaOwners struct {
	User    entity.UserID
	Project entity.ProjectID
	Domain  entity.DomainID
}

// ReplicaLines are one line for each occupied slot and for each session count.
type ReplicaLines struct{ Occupied, Sessions []string }

// ReplicasOf exposes what the suggestion adds for the replicas without a session.
func ReplicasOf(ctx context.Context, s *Store, tx pgx.Tx, owners ReplicaOwners) (ReplicaLines, error) {
	var out ReplicaLines
	got, err := s.suggestReplicas(ctx, tx, replicaOwners{user: owners.User, project: owners.Project, domain: owners.Domain})
	for _, r := range got.occupied {
		out.Occupied = append(out.Occupied, fmt.Sprintf("%s %s %s", r.Scope, r.SlotName, r.Quantity))
	}
	for _, r := range got.counts {
		out.Sessions = append(out.Sessions, fmt.Sprintf("%s %d", r.Scope, r.Sessions))
	}
	return out, err
}
