package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// domainRows is the domain table as the standard operations see it: standard.Lifetime,
// standard.Edit and standard.Searchable.
type domainRows struct {
	s *Store
}

func (domainRows) Type() entity.Type { return domain.Type() }

func (domainRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   domain.GetOperation(),
		Update:                domain.UpdateOperation(),
		SoftDelete:            domain.SoftDeleteOperation(),
		Restore:               domain.RestoreOperation(),
		Purge:                 domain.PurgeOperation(),
		BulkGet:               domain.BulkGetOperation(),
		PartialBulkUpdate:     domain.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: domain.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    domain.PartialBulkRestoreOperation(),
		PartialBulkPurge:      domain.PartialBulkPurgeOperation(),
	}
}

func (domainRows) ValidateIDs(op errcode.Operation, ids []entity.DomainID) error {
	return domain.ValidateBulkIDs(op, ids)
}

func (r domainRows) Read(ctx context.Context, tx pgx.Tx, id entity.DomainID, op errcode.Operation) (domain.Domain, error) {
	got, err := r.s.q.GetDomain(ctx, tx, id)
	if err != nil {
		return domain.Domain{}, db.TranslateError(err, domain.Type(), op)
	}
	return toDomain(got), nil
}

func (domainRows) Updatable(cur domain.Domain) error {
	return domain.CheckUpdatable(cur.State, cur.DesiredState)
}

func (r domainRows) UpdateRow(id entity.DomainID, in domain.UpdateInput) row.Updater[domain.Domain] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (r domainRows) SoftDeleteRow(id entity.DomainID) row.Updater[domain.Domain] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.SoftDelete, statement: softDeleteStatement{},
		guard: notPurged{q: r.s.q, id: id, op: errcode.SoftDelete, conflict: domain.Conflicts().SoftDelete()}}
}

func (r domainRows) RestoreRow(id entity.DomainID) row.Updater[domain.Domain] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.Restore, statement: restoreStatement{},
		guard: notPurged{q: r.s.q, id: id, op: errcode.Restore, conflict: domain.Conflicts().Restore()}}
}

func (r domainRows) RequestPurgeRow(id entity.DomainID) row.PurgeRequester[domain.Domain] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.Purge, statement: purgeRequestStatement{},
		guard: purgeAccepted{q: r.s.q, id: id}}
}

func (domainRows) SearchOp() rbac.GlobalOp { return domain.SearchOperation() }

func (r domainRows) Searcher() *search.Searcher[domain.Domain] { return r.s.searcher }

func (r domainRows) SearchQuery(in domain.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: r.s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// registryRows is the relation table of domains and container registries as
// standard.GlobalSearch sees it. The order is the domain id, then the registry id.
type registryRows struct {
	s *Store
}

func (registryRows) SearchOp() rbac.GlobalOp { return domain.SearchRegistriesOperation() }

func (r registryRows) Searcher() *search.Searcher[domain.RegistryRelation] {
	return r.s.registrySearcher
}

func (r registryRows) SearchQuery(in domain.RegistrySearchInput) (search.Query, error) {
	return search.Query{Where: r.s.registryFilters.Cond(in.Filter), Page: in.Page, Columns: registryColumns(), Skip: in.Skip}, nil
}
