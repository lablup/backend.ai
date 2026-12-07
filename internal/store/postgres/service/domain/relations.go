package domainstore

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/ops"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/service/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// CreateContainerRegistryRelations relates each domain and container registry pair named, in
// one transaction, and returns the pairs it related in the order named. A pair that is
// related already is skipped. The permission is asked of every domain and every registry
// named, and one end refused refuses all. A pair named twice, a domain or a registry that
// does not exist, or a domain whose purge is requested or under way is an error and
// changes nothing.
func (s *Store) CreateContainerRegistryRelations(ctx context.Context, in domain.RegistryRelationsInput) ([]domain.RegistryRelation, error) {
	op := domain.CreateRegistryRelationsOperation()
	return operate.Relation(ctx, s.env, operate.RelationCall[[]domain.RegistryRelation]{
		Op:   op,
		Ends: in.Ends(),
		Body: func(ctx context.Context, tx pgx.Tx) ([]domain.RegistryRelation, error) {
			if err := s.checkRelationEnds(ctx, tx, op.CodeOperation, in); err != nil {
				return nil, err
			}
			var created []domain.RegistryRelation
			for _, item := range in.Items {
				inserted, err := ops.CreateRelation(ctx, s.graph, tx, registryRelationCreate{q: s.q, code: op.CodeOperation, item: item})
				if err != nil {
					return nil, err
				}
				if inserted {
					created = append(created, item)
				}
			}
			return created, nil
		},
	})
}

// PurgeContainerRegistryRelations unrelates each domain and container registry pair named, in
// one transaction, and returns the pairs it unrelated in the order named. A pair that is not
// related is skipped. The permission and the errors are those of
// CreateContainerRegistryRelations.
func (s *Store) PurgeContainerRegistryRelations(ctx context.Context, in domain.RegistryRelationsInput) ([]domain.RegistryRelation, error) {
	op := domain.PurgeRegistryRelationsOperation()
	return operate.Relation(ctx, s.env, operate.RelationCall[[]domain.RegistryRelation]{
		Op:   op,
		Ends: in.Ends(),
		Body: func(ctx context.Context, tx pgx.Tx) ([]domain.RegistryRelation, error) {
			if err := s.checkRelationEnds(ctx, tx, op.CodeOperation, in); err != nil {
				return nil, err
			}
			var purged []domain.RegistryRelation
			for _, item := range in.Items {
				deleted, err := ops.PurgeRelation(ctx, s.graph, tx, registryRelationPurge{q: s.q, code: op.CodeOperation, item: item})
				if err != nil {
					return nil, err
				}
				if deleted {
					purged = append(purged, item)
				}
			}
			return purged, nil
		},
	})
}

// checkRelationEnds validates the input and returns NotFound for a domain or a registry that
// does not exist. A domain whose purge is requested or under way is a conflict, as for an
// update; a soft deleted domain is accepted. The domains are locked in the order of their
// ids, so a purge request waits for the run and two runs do not wait for each other. A
// foreign key would refuse a missing end as well, without saying which.
func (s *Store) checkRelationEnds(ctx context.Context, tx pgx.Tx, code errcode.Operation, in domain.RegistryRelationsInput) error {
	if err := in.Validate(code); err != nil {
		return err
	}
	domains := make([]entity.DomainID, 0, len(in.Items))
	registries := make([]entity.ContainerRegistryID, 0, len(in.Items))
	for _, item := range in.Items {
		domains = append(domains, item.DomainID)
		registries = append(registries, item.RegistryID)
	}
	domains = slices.CompactFunc(slices.SortedFunc(slices.Values(domains), func(a, b entity.DomainID) int {
		return cmp.Compare(a.UUID().String(), b.UUID().String())
	}), func(a, b entity.DomainID) bool { return a == b })
	for _, id := range domains {
		cur, found, err := postgres.Optional(s.q.LockDomain(ctx, tx, id))
		if err != nil {
			return postgres.TranslateError(err, domain.Type(), code)
		}
		if !found {
			return errcode.NewEntity(domain.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("domain %s does not exist", id))
		}
		if err := domain.CheckUpdatable(lifecycle.State(cur.State), lifecycle.DesiredState(cur.DesiredState.String)); err != nil {
			return err
		}
	}
	return s.checkRegistries(ctx, tx, code, registries)
}

func (s *Store) checkRegistries(ctx context.Context, tx pgx.Tx, code errcode.Operation, registries []entity.ContainerRegistryID) error {
	ids := make([]uuid.UUID, len(registries))
	for i, id := range registries {
		ids[i] = id.UUID()
	}
	existing, err := s.q.ListExistingRegistries(ctx, tx, ids)
	if err != nil {
		return postgres.TranslateError(err, domain.Type(), code)
	}
	have := make(map[entity.ContainerRegistryID]struct{}, len(existing))
	for _, id := range existing {
		have[id] = struct{}{}
	}
	for _, id := range registries {
		if _, ok := have[id]; !ok {
			return errcode.NewEntity(domain.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("container registry %s does not exist", id))
		}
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
