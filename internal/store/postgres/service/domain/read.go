package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// LookupName resolves a domain name into the id of the domain it names, which the
// principal must be able to read. A name that names nothing and a domain the principal
// cannot read have the same answer (InvalidInput), except for a superadmin, who gets the
// NotFound. It reads from the primary and records no audit entry.
func (s *Store) LookupName(ctx context.Context, name entity.DomainName) (entity.DomainID, error) {
	return operate.Lookup(ctx, s.env, operate.LookupCall[entity.DomainID, entity.DomainID]{
		Op:   domain.LookupOperation(),
		Read: postgres.ReadPrimary,
		Find: func(ctx context.Context, tx pgx.Tx) (entity.DomainID, error) {
			id, err := s.q.LookupDomain(ctx, tx, name)
			if err != nil {
				return entity.DomainID{}, postgres.TranslateError(err, domain.Type(), errcode.Read)
			}
			return id, nil
		},
		Body: func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) { return id, nil },
	})
}

// LookupNames resolves domain names into the domains they name, in the order of names.
// One name that names nothing, or one domain the principal cannot read, refuses the whole
// read with the same InvalidInput. It reads from the primary and records no audit entry.
func (s *Store) LookupNames(ctx context.Context, names []entity.DomainName) ([]domain.Resolved, error) {
	if err := domain.ValidateBulkNames(names); err != nil {
		return nil, err
	}
	return operate.LookupBulk(ctx, s.env, operate.LookupBulkCall[entity.DomainID, []domain.Resolved]{
		Op:   domain.LookupNamesOperation(),
		Read: postgres.ReadPrimary,
		Find: func(ctx context.Context, tx pgx.Tx) ([]entity.DomainID, error) {
			found, err := s.resolve(ctx, tx, names)
			if err != nil {
				return nil, err
			}
			ids := make([]entity.DomainID, len(names))
			for i, n := range names {
				ids[i] = found[n]
			}
			return ids, nil
		},
		Body: func(_ context.Context, _ pgx.Tx, ids []entity.DomainID) ([]domain.Resolved, error) {
			out := make([]domain.Resolved, len(ids))
			for i, id := range ids {
				out[i] = domain.Resolved{Name: names[i], ID: id}
			}
			return out, nil
		},
	})
}

// resolve returns the id of each name, or the NotFound of the first name that names no domain.
func (s *Store) resolve(ctx context.Context, tx pgx.Tx, names []entity.DomainName) (map[entity.DomainName]entity.DomainID, error) {
	rows, err := s.q.LookupDomains(ctx, tx, nameStrings(names))
	if err != nil {
		return nil, postgres.TranslateError(err, domain.Type(), errcode.Read)
	}
	found := make(map[entity.DomainName]entity.DomainID, len(rows))
	for _, r := range rows {
		found[r.Name] = r.ID
	}
	for _, n := range names {
		if _, ok := found[n]; !ok {
			return nil, errcode.NewEntity(domain.Type(), errcode.Read, errcode.NotFound).WithMsg("a domain name names no domain")
		}
	}
	return found, nil
}

func nameStrings(names []entity.DomainName) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = string(n)
	}
	return out
}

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

// History returns a page of the transition history of a domain, the newest first. It reads
// from the standby when the standby replayed the permission position of the request: the
// data may be late for a short time, so it does not wait for the writes of the requesting
// user (BEP-1094). A read records no audit entry.
func (s *Store) History(ctx context.Context, id entity.DomainID, page query.Page) (query.Result[lifecycle.HistoryEntry], error) {
	return operate.ReadSingle(ctx, s.env, operate.SingleCall[entity.DomainID, query.Result[lifecycle.HistoryEntry]]{
		Op:   domain.HistoryOperation(),
		ID:   id,
		Read: postgres.ReadStandbyPermissionOnly,
		Body: func(ctx context.Context, tx pgx.Tx) (query.Result[lifecycle.HistoryEntry], error) {
			return s.readHist.List(ctx, tx, id.Runtime(), page)
		},
	})
}
