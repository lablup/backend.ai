package entitylabelstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[entitylabel.OrderField]) {
	return s.spec, s.orders
}

// PageWith runs the statement of List for the owners with the connection conn.
func (s *Store) PageWith(ctx context.Context, conn search.DB, in entitylabel.ListInput) ([]entitylabel.List, error) {
	owners := listRead{s: s, in: in}.Parents()
	return listRead{s: s, in: in}.page(ctx, conn, owners)
}
