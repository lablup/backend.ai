package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// BulkGet reads each domain of ids, whatever its desired state is. A domain the principal
// cannot read or that does not exist is in Failed and does not undo the others. It reads
// from the primary (BEP-1094: `nodes` reads the primary) and records no audit entry.
func (s *Store) BulkGet(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, domain.Domain], error) {
	if err := domain.ValidateBulkIDs(errcode.Read, ids); err != nil {
		return query.Partial[entity.DomainID, domain.Domain]{}, err
	}
	return operate.ReadBulk(ctx, s.env, operate.BulkReadCall[entity.DomainID, domain.Domain]{
		Op:   domain.BulkGetOperation(),
		Read: postgres.ReadPrimary,
		IDs:  ids,
		Apply: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (domain.Domain, error) {
			return s.get(ctx, tx, id, errcode.Read)
		},
	})
}
