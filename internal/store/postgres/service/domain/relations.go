package domainstore

import (
	"context"
	"fmt"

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

// UpdateContainerRegistryRelations sets the container registries of a domain to the ones
// named, in one transaction: a registry not related yet is related and a related one that
// is not named is unrelated. The permission is asked of the domain and of each registry
// named. An empty list unrelates every registry; a registry named twice, a domain or a
// registry that does not exist is an error and changes nothing.
func (s *Store) UpdateContainerRegistryRelations(ctx context.Context, in domain.RegistryRelationsInput) (domain.RegistryRelationChange, error) {
	return operate.Relation(ctx, s.env, operate.RelationCall[domain.RegistryRelationChange]{
		Op:   domain.UpdateRegistryRelationsOperation(),
		Ends: in.Ends(),
		Body: func(ctx context.Context, tx pgx.Tx) (domain.RegistryRelationChange, error) {
			return s.updateRegistryRelations(ctx, tx, in)
		},
	})
}

func (s *Store) updateRegistryRelations(ctx context.Context, tx pgx.Tx, in domain.RegistryRelationsInput) (domain.RegistryRelationChange, error) {
	if err := in.Validate(); err != nil {
		return domain.RegistryRelationChange{}, err
	}
	if err := s.checkRelationEnds(ctx, tx, in); err != nil {
		return domain.RegistryRelationChange{}, err
	}
	current, err := s.q.ListDomainRegistryRelations(ctx, tx, in.DomainID)
	if err != nil {
		return domain.RegistryRelationChange{}, postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	change := diffRegistries(current, in.RegistryIDs)
	for _, id := range change.Unlinked {
		if _, err := ops.PurgeRelation(ctx, s.graph, tx, registryRelationPurge{q: s.q, domain: in.DomainID, registry: id}); err != nil {
			return domain.RegistryRelationChange{}, err
		}
	}
	for _, id := range change.Linked {
		if _, err := ops.CreateRelation(ctx, s.graph, tx, registryRelationCreate{q: s.q, domain: in.DomainID, registry: id}); err != nil {
			return domain.RegistryRelationChange{}, err
		}
	}
	return change, nil
}

// checkRelationEnds locks the row of the domain, so the updates of one domain run one after
// another and the last one decides the list, and returns NotFound for a domain or a
// registry that does not exist. A domain whose purge is requested or under way is a
// conflict, as for an update; a soft deleted domain is updated. A foreign key would refuse them as well, without saying
// which.
func (s *Store) checkRelationEnds(ctx context.Context, tx pgx.Tx, in domain.RegistryRelationsInput) error {
	cur, found, err := postgres.Optional(s.q.LockDomain(ctx, tx, in.DomainID))
	if err != nil {
		return postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	if !found {
		return errcode.NewEntity(domain.Type(), errcode.Update, errcode.NotFound)
	}
	if err := domain.CheckUpdatable(lifecycle.State(cur.State), lifecycle.DesiredState(cur.DesiredState.String)); err != nil {
		return err
	}
	if len(in.RegistryIDs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(in.RegistryIDs))
	for i, id := range in.RegistryIDs {
		ids[i] = id.UUID()
	}
	existing, err := s.q.ListExistingRegistries(ctx, tx, ids)
	if err != nil {
		return postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	have := make(map[entity.ContainerRegistryID]struct{}, len(existing))
	for _, id := range existing {
		have[id] = struct{}{}
	}
	for _, id := range in.RegistryIDs {
		if _, ok := have[id]; !ok {
			return errcode.NewEntity(domain.Type(), errcode.Update, errcode.NotFound).WithMsg(fmt.Sprintf("container registry %s does not exist", id))
		}
	}
	return nil
}

// diffRegistries returns the registries of want that current lacks, in the order of want,
// and the ones of current that want lacks, in the order of current.
func diffRegistries(current, want []entity.ContainerRegistryID) domain.RegistryRelationChange {
	related := make(map[entity.ContainerRegistryID]struct{}, len(current))
	for _, id := range current {
		related[id] = struct{}{}
	}
	named := make(map[entity.ContainerRegistryID]struct{}, len(want))
	var change domain.RegistryRelationChange
	for _, id := range want {
		named[id] = struct{}{}
		if _, ok := related[id]; !ok {
			change.Linked = append(change.Linked, id)
		}
	}
	for _, id := range current {
		if _, ok := named[id]; !ok {
			change.Unlinked = append(change.Unlinked, id)
		}
	}
	return change
}

// registryRelationCreate is the ops.RelationCreator of one row of
// domain_container_registry_relations. The domain is the scope and the registry the target.
type registryRelationCreate struct {
	q        *sqlgen.Queries
	domain   entity.DomainID
	registry entity.ContainerRegistryID
}

func (c registryRelationCreate) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.q.InsertDomainRegistryRelation(ctx, tx, sqlgen.InsertDomainRegistryRelationParams{DomainID: c.domain, ContainerRegistryID: c.registry})
	if err != nil {
		return false, postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	return n == 1, nil
}

func (c registryRelationCreate) Pair() ops.Pair {
	return ops.Pair{Scope: c.domain.Runtime(), Target: c.registry.Runtime()}
}

func (registryRelationCreate) Preconditions() []ops.Precondition { return nil }

// registryRelationPurge is the ops.RelationPurger of the same row.
type registryRelationPurge struct {
	q        *sqlgen.Queries
	domain   entity.DomainID
	registry entity.ContainerRegistryID
}

func (p registryRelationPurge) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteDomainRegistryRelation(ctx, tx, sqlgen.DeleteDomainRegistryRelationParams{DomainID: p.domain, ContainerRegistryID: p.registry})
	if err != nil {
		return false, postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	return n == 1, nil
}

func (p registryRelationPurge) Pair() ops.Pair {
	return ops.Pair{Scope: p.domain.Runtime(), Target: p.registry.Runtime()}
}

func (registryRelationPurge) Conflicts() []ops.Conflict { return nil }
