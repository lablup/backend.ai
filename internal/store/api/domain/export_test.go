package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[domain.OrderField]) { return s.spec, s.orders }

// NewFilters and NewRegistryFilters build the filter declarations, which need no database.
func NewFilters() search.FilterSpec[domain.Filter] { return newFilters() }

func NewRegistryFilters() search.FilterSpec[domain.RegistryFilter] { return newRegistryFilters() }

// UpdateLifetime runs the update of the spec of op ("delete", "restore" or "purge") on the
// domain in tx, without the guards, as the statement of a request does. found is false for
// Missing.
func (s *Store) UpdateLifetime(ctx context.Context, tx pgx.Tx, op string, id entity.DomainID) (domain.Domain, bool, error) {
	specs := map[string]row.Updater[domain.Domain]{"delete": s.rows.SoftDeleteRow(id), "restore": s.rows.RestoreRow(id), "purge": s.rows.RequestPurgeRow(id)}
	u, err := specs[op].Update(ctx, tx)
	return u.Value, u.Change != row.Missing, err
}
