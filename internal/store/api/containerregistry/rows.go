package registrystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// registryRows is the container_registries table as the standard operations see it:
// standard.Rows, standard.Edit and standard.Searchable.
type registryRows struct {
	s *Store
}

func (registryRows) Type() entity.Type { return containerregistry.Type() }

func (registryRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               containerregistry.GetOperation(),
		Update:            containerregistry.UpdateOperation(),
		Purge:             containerregistry.PurgeOperation(),
		BulkGet:           containerregistry.BulkGetOperation(),
		PartialBulkUpdate: containerregistry.PartialBulkUpdateOperation(),
		PartialBulkPurge:  containerregistry.PartialBulkPurgeOperation(),
	}
}

func (registryRows) ValidateIDs(op errcode.Operation, ids []entity.ContainerRegistryID) error {
	return containerregistry.ValidateBulkIDs(op, ids)
}

func (r registryRows) Read(ctx context.Context, tx pgx.Tx, id entity.ContainerRegistryID, op errcode.Operation) (containerregistry.Registry, error) {
	got, err := r.s.q.GetContainerRegistry(ctx, tx, id)
	if err != nil {
		return containerregistry.Registry{}, db.TranslateError(err, containerregistry.Type(), op)
	}
	return toRegistry(got)
}

func (registryRows) Updatable(cur containerregistry.Registry) error {
	return containerregistry.CheckUpdatable(cur.State, cur.DesiredState)
}

func (r registryRows) UpdateRow(id entity.ContainerRegistryID, in containerregistry.UpdateInput) row.Updater[containerregistry.Registry] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

// SoftDeleteRow is not used: a server has no soft delete.
func (registryRows) SoftDeleteRow(entity.ContainerRegistryID) row.Updater[containerregistry.Registry] {
	return noLifetime{}
}

// RestoreRow is not used: a server has no soft delete.
func (registryRows) RestoreRow(entity.ContainerRegistryID) row.Updater[containerregistry.Registry] {
	return noLifetime{}
}

// RequestPurgeRow asks the worker to delete a ready server with its namespaces.
func (r registryRows) RequestPurgeRow(id entity.ContainerRegistryID) row.PurgeRequester[containerregistry.Registry] {
	return purgeRequestSpec{q: r.s.q, id: id}
}

func (registryRows) SearchOp() rbac.GlobalOp { return containerregistry.SearchOperation() }

func (r registryRows) Searcher() *search.Searcher[containerregistry.Registry] { return r.s.searcher }

func (r registryRows) SearchQuery(in containerregistry.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: r.s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: registryColumns(), Skip: in.Skip}, nil
}
