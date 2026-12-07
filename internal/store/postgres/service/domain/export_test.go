package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[domain.OrderField]) { return s.spec, s.orders }

// UpdateLifetime runs the update of the spec of op ("delete", "restore" or "purge") on the
// domain in tx, without the guards, as the statement of a request does.
func (s *Store) UpdateLifetime(ctx context.Context, tx pgx.Tx, op string, id entity.DomainID) (domain.Domain, bool, error) {
	specs := map[string]*lifetimeSpec{"delete": s.softDeleteSpec(id), "restore": s.restoreSpec(id), "purge": s.purgeRequestSpec(id)}
	return specs[op].Update(ctx, tx)
}
