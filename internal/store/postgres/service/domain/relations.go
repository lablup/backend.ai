package domainstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/ops"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/service/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// RegistryRelations is the answer of a partial bulk link or unlink: the pairs it changed, in
// the order named, and the pairs it did not, each with the reason.
type RegistryRelations = query.Partial[domain.RegistryRelation, domain.RegistryRelation]

// LinkRegistry relates one domain and one container registry. The permission is asked of
// both ends. A pair that is related already is a conflict, the same error as in Failed of
// PartialBulkLinkRegistries. A domain or a registry that does not exist is not found, and a
// domain whose purge is requested or under way is a conflict, as for an update.
func (s *Store) LinkRegistry(ctx context.Context, item domain.RegistryRelation) (domain.RegistryRelation, error) {
	op, ends := domain.LinkRegistryOperation(), item.Ends()
	return operate.Relation(ctx, s.env, operate.RelationCall[domain.RegistryRelation]{
		Op:   op,
		Ends: ends[:],
		Body: func(ctx context.Context, tx pgx.Tx) (domain.RegistryRelation, error) {
			if err := s.checkRelation(ctx, tx, op.CodeOperation, item); err != nil {
				return item, err
			}
			inserted, err := ops.CreateRelation(ctx, s.graph, tx, registryRelationCreate{q: s.q, code: op.CodeOperation, item: item})
			if err != nil {
				return item, err
			}
			if !inserted {
				return item, relatedAlready(op.CodeOperation)
			}
			return item, nil
		},
	})
}

// relatedAlready is the conflict of a link of a pair that is related.
func relatedAlready(code errcode.Operation) error {
	return errcode.NewEntity(domain.Type(), code, errcode.Conflict).WithMsg("the container registry is related to the domain already")
}

// UnlinkRegistry unrelates one domain and one container registry and answers the pair it
// removed. The permission and the failures are those of LinkRegistry, and a pair that is not
// related is not found.
func (s *Store) UnlinkRegistry(ctx context.Context, item domain.RegistryRelation) (domain.RegistryRelation, error) {
	op, ends := domain.UnlinkRegistryOperation(), item.Ends()
	return operate.Relation(ctx, s.env, operate.RelationCall[domain.RegistryRelation]{
		Op:   op,
		Ends: ends[:],
		Body: func(ctx context.Context, tx pgx.Tx) (domain.RegistryRelation, error) {
			if err := s.checkRelation(ctx, tx, op.CodeOperation, item); err != nil {
				return item, err
			}
			deleted, err := ops.PurgeRelation(ctx, s.graph, tx, registryRelationPurge{q: s.q, code: op.CodeOperation, item: item})
			if err != nil {
				return item, err
			}
			if !deleted {
				return item, errcode.NewEntity(domain.Type(), op.CodeOperation, errcode.NotFound).WithMsg("the container registry is not related to the domain")
			}
			return item, nil
		},
	})
}

// BulkGetRegistries reads the relation of each pair named. The permission is asked of both
// ends of each pair, and a pair with a refused end, or that is not related, is in Failed with
// Forbidden or NotFound; the other pairs are answered. It reads from the primary (`nodes`
// reads the primary) and records no audit entry. At least one pair and each once.
func (s *Store) BulkGetRegistries(ctx context.Context, items []domain.RegistryRelation) (RegistryRelations, error) {
	op := domain.BulkGetRegistriesOperation()
	return operate.ReadRelationBulk(ctx, s.env, operate.RelationBulkReadCall[domain.RegistryRelation, domain.RegistryRelation]{
		Op:    op,
		Read:  postgres.ReadPrimary,
		Items: items,
		Ends:  domain.RegistryRelation.Ends,
		Apply: func(ctx context.Context, tx pgx.Tx, item domain.RegistryRelation) (domain.RegistryRelation, error) {
			related, err := s.q.DomainRegistryRelationExists(ctx, tx, sqlgen.DomainRegistryRelationExistsParams{DomainID: item.DomainID, ContainerRegistryID: item.RegistryID})
			if err != nil {
				return item, postgres.TranslateError(err, domain.Type(), op.CodeOperation)
			}
			if !related {
				return item, errcode.NewEntity(domain.Type(), op.CodeOperation, errcode.NotFound).WithMsg("the container registry is not related to the domain")
			}
			return item, nil
		},
	})
}

// PartialBulkLinkRegistries relates each domain and container registry pair named and
// answers for each pair. The permission is asked of the domain and of the registry of each
// pair, and a pair with a refused end is in Failed with Forbidden. A pair that is related
// already is a conflict, a domain or a registry that does not exist is not found, and a
// domain whose purge is requested or under way is a conflict, as for an update; each is in
// Failed and the other pairs are processed. At least one pair and at most MaxBulkItems,
// each pair once.
func (s *Store) PartialBulkLinkRegistries(ctx context.Context, items []domain.RegistryRelation) (RegistryRelations, error) {
	op := domain.PartialBulkLinkRegistriesOperation()
	return s.relationBulk(ctx, op, items, func(ctx context.Context, tx pgx.Tx, item domain.RegistryRelation) (domain.RegistryRelation, error) {
		if err := s.checkRelation(ctx, tx, op.CodeOperation, item); err != nil {
			return item, err
		}
		inserted, err := ops.CreateRelation(ctx, s.graph, tx, registryRelationCreate{q: s.q, code: op.CodeOperation, item: item})
		if err != nil {
			return item, err
		}
		if !inserted {
			return item, relatedAlready(op.CodeOperation)
		}
		return item, nil
	})
}

// PartialBulkUnlinkRegistries unrelates each domain and container registry pair named and
// answers for each pair. The permission and the failures are those of
// PartialBulkLinkRegistries, and a pair that is not related is not found.
func (s *Store) PartialBulkUnlinkRegistries(ctx context.Context, items []domain.RegistryRelation) (RegistryRelations, error) {
	op := domain.PartialBulkUnlinkRegistriesOperation()
	return s.relationBulk(ctx, op, items, func(ctx context.Context, tx pgx.Tx, item domain.RegistryRelation) (domain.RegistryRelation, error) {
		if err := s.checkRelation(ctx, tx, op.CodeOperation, item); err != nil {
			return item, err
		}
		deleted, err := ops.PurgeRelation(ctx, s.graph, tx, registryRelationPurge{q: s.q, code: op.CodeOperation, item: item})
		if err != nil {
			return item, err
		}
		if !deleted {
			return item, errcode.NewEntity(domain.Type(), op.CodeOperation, errcode.NotFound).WithMsg("the container registry is not related to the domain")
		}
		return item, nil
	})
}

func (s *Store) relationBulk(ctx context.Context, op rbac.BulkOp, items []domain.RegistryRelation, apply func(context.Context, pgx.Tx, domain.RegistryRelation) (domain.RegistryRelation, error)) (RegistryRelations, error) {
	if err := domain.ValidateRegistryRelations(op.CodeOperation, items); err != nil {
		return RegistryRelations{}, err
	}
	return operate.RelationBulk(ctx, s.env, operate.RelationBulkCall[domain.RegistryRelation, domain.RegistryRelation]{
		Op:    op,
		Items: items,
		Ends:  domain.RegistryRelation.Ends,
		Apply: apply,
	})
}

// checkRelation returns NotFound for a domain or a registry that does not exist. A domain
// whose purge is requested or under way is a conflict, as for an update; a soft deleted
// domain is accepted. A foreign key would refuse a missing end as well, without saying which.
func (s *Store) checkRelation(ctx context.Context, tx pgx.Tx, code errcode.Operation, item domain.RegistryRelation) error {
	cur, found, err := postgres.Optional(s.q.GetDomain(ctx, tx, item.DomainID))
	if err != nil {
		return postgres.TranslateError(err, domain.Type(), code)
	}
	if !found {
		return errcode.NewEntity(domain.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("domain %s does not exist", item.DomainID))
	}
	if err := domain.CheckUpdatable(lifecycle.State(cur.State), lifecycle.DesiredState(cur.DesiredState.String)); err != nil {
		return err
	}
	existing, err := s.q.ListExistingRegistries(ctx, tx, []uuid.UUID{item.RegistryID.UUID()})
	if err != nil {
		return postgres.TranslateError(err, domain.Type(), code)
	}
	if len(existing) == 0 {
		return errcode.NewEntity(domain.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("container registry %s does not exist", item.RegistryID))
	}
	return nil
}

// registryRelationCreate is the ops.RelationCreator of one row of
// domain_container_registry_relations. The domain is the scope and the registry the target.
type registryRelationCreate struct {
	q    *sqlgen.Queries
	code errcode.Operation
	item domain.RegistryRelation
}

func (c registryRelationCreate) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.q.InsertDomainRegistryRelation(ctx, tx, sqlgen.InsertDomainRegistryRelationParams{DomainID: c.item.DomainID, ContainerRegistryID: c.item.RegistryID})
	if err != nil {
		return false, postgres.TranslateError(err, domain.Type(), c.code)
	}
	return n == 1, nil
}

func (c registryRelationCreate) Pair() ops.Pair {
	return ops.Pair{Scope: c.item.DomainID.Runtime(), Target: c.item.RegistryID.Runtime()}
}

func (registryRelationCreate) Preconditions() []ops.Precondition { return nil }

// registryRelationPurge is the ops.RelationPurger of the same row.
type registryRelationPurge struct {
	q    *sqlgen.Queries
	code errcode.Operation
	item domain.RegistryRelation
}

func (p registryRelationPurge) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteDomainRegistryRelation(ctx, tx, sqlgen.DeleteDomainRegistryRelationParams{DomainID: p.item.DomainID, ContainerRegistryID: p.item.RegistryID})
	if err != nil {
		return false, postgres.TranslateError(err, domain.Type(), p.code)
	}
	return n == 1, nil
}

func (p registryRelationPurge) Pair() ops.Pair {
	return ops.Pair{Scope: p.item.DomainID.Runtime(), Target: p.item.RegistryID.Runtime()}
}

func (registryRelationPurge) Conflicts() []ops.Conflict { return nil }
