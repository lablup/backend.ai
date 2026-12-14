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
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// RegistryRelations is the answer of a partial bulk link or unlink: the pairs it changed, in
// the order named, and the pairs it did not, each with the reason.
type RegistryRelations = query.Partial[domain.RegistryRelation, domain.RegistryRelation]

// RegistryStore runs the operations of the relation of domains and container registries.
// Get it with Store.Registries.
type RegistryStore struct {
	s *Store
}

// Registries returns the store of the relation of domains and container registries.
func (s *Store) Registries() *RegistryStore { return &RegistryStore{s: s} }

// Link relates one domain and one container registry. The permission is asked of
// both ends. A pair that is related already is a conflict, the same error as in Failed of
// PartialBulkLink. A domain or a registry that does not exist is not found, and a
// domain whose purge is requested or under way is a conflict, as for an update.
func (r *RegistryStore) Link(ctx context.Context, item domain.RegistryRelation) (domain.RegistryRelation, error) {
	return pipeline.Write(ctx, r.s.std.Pipeline, relationWrite{s: r.s, item: item, change: relationLink})
}

// relatedAlready is the conflict of a link of a pair that is related.
func relatedAlready(code errcode.Operation) error {
	return errcode.NewEntity(domain.Type(), code, errcode.Conflict).WithMsg("the container registry is related to the domain already")
}

// Unlink unrelates one domain and one container registry and answers the pair it
// removed. The permission and the failures are those of Link, and a pair that is not
// related is not found.
func (r *RegistryStore) Unlink(ctx context.Context, item domain.RegistryRelation) (domain.RegistryRelation, error) {
	return pipeline.Write(ctx, r.s.std.Pipeline, relationWrite{s: r.s, item: item, change: relationUnlink})
}

// relationChange is a link or an unlink of a pair.
type relationChange int

const (
	relationLink relationChange = iota
	relationUnlink
)

// relationWrite is the write of RegistryStore.Link and RegistryStore.Unlink.
type relationWrite struct {
	s      *Store
	item   domain.RegistryRelation
	change relationChange
}

func (w relationWrite) Requirement() rbac.Requirement {
	op := domain.LinkRegistryOperation()
	if w.change == relationUnlink {
		op = domain.UnlinkRegistryOperation()
	}
	ends := w.item.Ends()
	return rbac.RelationRequirement{Op: op, Ends: ends[:]}
}

func (w relationWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (domain.RegistryRelation, error) {
	return w.s.applyRelation(ctx, tx, pairChange{code: w.Requirement().Operation().CodeOperation, item: w.item, change: w.change})
}

// pairChange is a link or an unlink of one pair, with the operation an error names.
type pairChange struct {
	code   errcode.Operation
	item   domain.RegistryRelation
	change relationChange
}

// applyRelation links or unlinks one pair in the transaction.
func (s *Store) applyRelation(ctx context.Context, tx pgx.Tx, c pairChange) (domain.RegistryRelation, error) {
	code, item := c.code, c.item
	if err := s.checkRelation(ctx, tx, code, item); err != nil {
		return item, err
	}
	switch c.change {
	case relationLink:
		inserted, err := row.CreateRelation(ctx, s.graph, tx, registryRelationCreate{q: s.q, code: code, item: item})
		if err != nil {
			return item, err
		}
		if !inserted {
			return item, relatedAlready(code)
		}
	case relationUnlink:
		deleted, err := row.PurgeRelation(ctx, s.graph, tx, registryRelationPurge{q: s.q, code: code, item: item})
		if err != nil {
			return item, err
		}
		if !deleted {
			return item, notRelated(code)
		}
	}
	return item, nil
}

// notRelated is the miss of a pair that is not related.
func notRelated(code errcode.Operation) error {
	return errcode.NewEntity(domain.Type(), code, errcode.NotFound).WithMsg("the container registry is not related to the domain")
}

// BulkGet reads the relation of each pair named. The permission is asked of both
// ends of each pair, and a pair with a refused end, or that is not related, is in Failed with
// Forbidden or NotFound; the other pairs are answered. It reads from the primary (`nodes`
// reads the primary) and records no audit entry. At least one pair and each once.
func (r *RegistryStore) BulkGet(ctx context.Context, items []domain.RegistryRelation) (RegistryRelations, error) {
	return pipeline.ReadBulk(ctx, r.s.std.Pipeline, bulkGetRegistries{registryPairs: items, s: r.s})
}

// registryPairs is the items of a bulk operation on relations: each item is one pair, and
// its ends are the domain and the registry.
type registryPairs []domain.RegistryRelation

func (p registryPairs) Items() []domain.RegistryRelation { return p }

func (registryPairs) Targets(item domain.RegistryRelation) []entity.RuntimeID {
	ends := item.Ends()
	return ends[:]
}

// bulkGetRegistries is the read of RegistryStore.BulkGet.
type bulkGetRegistries struct {
	registryPairs
	s *Store
}

func (bulkGetRegistries) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: domain.BulkGetRegistriesOperation(), Kind: rbac.BulkRelations}
}

func (bulkGetRegistries) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRegistries) Read(ctx context.Context, tx pgx.Tx, item domain.RegistryRelation) (domain.RegistryRelation, error) {
	code := domain.BulkGetRegistriesOperation().CodeOperation
	related, err := r.s.q.DomainRegistryRelationExists(ctx, tx, sqlgen.DomainRegistryRelationExistsParams{DomainID: item.DomainID, ContainerRegistryID: item.RegistryID})
	if err != nil {
		return item, db.TranslateError(err, domain.Type(), code)
	}
	if !related {
		return item, notRelated(code)
	}
	return item, nil
}

// PartialBulkLink relates each domain and container registry pair named and
// answers for each pair. The permission is asked of the domain and of the registry of each
// pair, and a pair with a refused end is in Failed with Forbidden. A pair that is related
// already is a conflict, a domain or a registry that does not exist is not found, and a
// domain whose purge is requested or under way is a conflict, as for an update; each is in
// Failed and the other pairs are processed. At least one pair and at most MaxBulkItems,
// each pair once.
func (r *RegistryStore) PartialBulkLink(ctx context.Context, items []domain.RegistryRelation) (RegistryRelations, error) {
	return r.s.relationBulk(ctx, bulkRelations{registryPairs: items, s: r.s, change: relationLink})
}

// PartialBulkUnlink unrelates each domain and container registry pair named and
// answers for each pair. The permission and the failures are those of
// PartialBulkLink, and a pair that is not related is not found.
func (r *RegistryStore) PartialBulkUnlink(ctx context.Context, items []domain.RegistryRelation) (RegistryRelations, error) {
	return r.s.relationBulk(ctx, bulkRelations{registryPairs: items, s: r.s, change: relationUnlink})
}

func (s *Store) relationBulk(ctx context.Context, w bulkRelations) (RegistryRelations, error) {
	if err := domain.ValidateRegistryRelations(w.Requirement().Op.CodeOperation, w.registryPairs); err != nil {
		return RegistryRelations{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

// bulkRelations is the write of RegistryStore.PartialBulkLink and RegistryStore.PartialBulkUnlink.
type bulkRelations struct {
	registryPairs
	s      *Store
	change relationChange
}

func (w bulkRelations) Requirement() rbac.BulkRequirement {
	op := domain.PartialBulkLinkRegistriesOperation()
	if w.change == relationUnlink {
		op = domain.PartialBulkUnlinkRegistriesOperation()
	}
	return rbac.BulkRequirement{Op: op, Kind: rbac.BulkRelations}
}

func (w bulkRelations) Write(ctx context.Context, tx pgx.Tx, item domain.RegistryRelation) (domain.RegistryRelation, error) {
	return w.s.applyRelation(ctx, tx, pairChange{code: w.Requirement().Op.CodeOperation, item: item, change: w.change})
}

// checkRelation returns NotFound for a domain or a registry that does not exist. A domain
// whose purge is requested or under way is a conflict, as for an update; a soft deleted
// domain is accepted. A foreign key would refuse a missing end as well, without saying which.
func (s *Store) checkRelation(ctx context.Context, tx pgx.Tx, code errcode.Operation, item domain.RegistryRelation) error {
	cur, found, err := db.Optional(s.q.GetDomain(ctx, tx, item.DomainID))
	if err != nil {
		return db.TranslateError(err, domain.Type(), code)
	}
	if !found {
		return errcode.NewEntity(domain.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("domain %s does not exist", item.DomainID))
	}
	if err := domain.CheckUpdatable(lifecycle.State(cur.State), lifecycle.DesiredState(cur.DesiredState.String)); err != nil {
		return err
	}
	existing, err := s.q.ListExistingRegistries(ctx, tx, []uuid.UUID{item.RegistryID.UUID()})
	if err != nil {
		return db.TranslateError(err, domain.Type(), code)
	}
	if len(existing) == 0 {
		return errcode.NewEntity(domain.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("container registry %s does not exist", item.RegistryID))
	}
	return nil
}

// registryRelationCreate is the row.RelationCreator of one row of
// domain_container_registry_relations. The domain is the scope and the registry the target.
type registryRelationCreate struct {
	q    *sqlgen.Queries
	code errcode.Operation
	item domain.RegistryRelation
}

func (c registryRelationCreate) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.q.InsertDomainRegistryRelation(ctx, tx, sqlgen.InsertDomainRegistryRelationParams{DomainID: c.item.DomainID, ContainerRegistryID: c.item.RegistryID})
	if err != nil {
		return false, db.TranslateError(err, domain.Type(), c.code)
	}
	return n == 1, nil
}

func (c registryRelationCreate) Pair() row.Pair {
	return row.Pair{Scope: c.item.DomainID.Runtime(), Target: c.item.RegistryID.Runtime()}
}

func (registryRelationCreate) Preconditions() []row.Precondition { return nil }

// registryRelationPurge is the row.RelationPurger of the same row.
type registryRelationPurge struct {
	q    *sqlgen.Queries
	code errcode.Operation
	item domain.RegistryRelation
}

func (p registryRelationPurge) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteDomainRegistryRelation(ctx, tx, sqlgen.DeleteDomainRegistryRelationParams{DomainID: p.item.DomainID, ContainerRegistryID: p.item.RegistryID})
	if err != nil {
		return false, db.TranslateError(err, domain.Type(), p.code)
	}
	return n == 1, nil
}

func (p registryRelationPurge) Pair() row.Pair {
	return row.Pair{Scope: p.item.DomainID.Runtime(), Target: p.item.RegistryID.Runtime()}
}

func (registryRelationPurge) Conflicts() []row.Conflict { return nil }
