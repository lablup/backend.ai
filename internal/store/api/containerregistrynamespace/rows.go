package namespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// namespaceRows is the container_registry_namespaces table as the standard operations see
// it: standard.Rows, standard.Edit and standard.Searchable.
type namespaceRows struct {
	s *Store
	// personal leaves out the customized images the acting user may not count, in the
	// images condition of a search. forUser sets it.
	personal search.Cond
}

// forUser returns the rows with the personal image condition of the acting user.
func (r namespaceRows) forUser(ctx context.Context) namespaceRows {
	r.personal = personalCond(ctx)
	return r
}

func (namespaceRows) Type() entity.Type { return registrynamespace.Type() }

func (namespaceRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               registrynamespace.GetOperation(),
		Update:            registrynamespace.UpdateOperation(),
		Purge:             registrynamespace.PurgeOperation(),
		BulkGet:           registrynamespace.BulkGetOperation(),
		PartialBulkUpdate: registrynamespace.PartialBulkUpdateOperation(),
		PartialBulkPurge:  registrynamespace.PartialBulkPurgeOperation(),
	}
}

func (namespaceRows) ValidateIDs(op errcode.Operation, ids []entity.ContainerRegistryNamespaceID) error {
	return registrynamespace.ValidateBulkIDs(op, ids)
}

func (r namespaceRows) Read(ctx context.Context, tx pgx.Tx, id entity.ContainerRegistryNamespaceID, op errcode.Operation) (registrynamespace.Namespace, error) {
	got, err := r.s.q.GetContainerRegistryNamespace(ctx, tx, id)
	if err != nil {
		return registrynamespace.Namespace{}, db.TranslateError(err, registrynamespace.Type(), op)
	}
	return toNamespace(got)
}

func (namespaceRows) Updatable(cur registrynamespace.Namespace) error {
	return registrynamespace.CheckUpdatable(cur.State, cur.DesiredState)
}

func (r namespaceRows) UpdateRow(id entity.ContainerRegistryNamespaceID, in registrynamespace.UpdateInput) row.Updater[registrynamespace.Namespace] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

// SoftDeleteRow is not used: a namespace has no soft delete.
func (namespaceRows) SoftDeleteRow(entity.ContainerRegistryNamespaceID) row.Updater[registrynamespace.Namespace] {
	return noLifetime{}
}

// RestoreRow is not used: a namespace has no soft delete.
func (namespaceRows) RestoreRow(entity.ContainerRegistryNamespaceID) row.Updater[registrynamespace.Namespace] {
	return noLifetime{}
}

// RequestPurgeRow asks the worker to delete a ready namespace with its images.
func (r namespaceRows) RequestPurgeRow(id entity.ContainerRegistryNamespaceID) row.PurgeRequester[registrynamespace.Namespace] {
	return purgeRequestSpec{q: r.s.q, id: id}
}

func (namespaceRows) SearchOp() rbac.GlobalOp { return registrynamespace.SearchOperation() }

func (r namespaceRows) Searcher() *search.Searcher[registrynamespace.Namespace] { return r.s.searcher }

func (r namespaceRows) SearchQuery(in registrynamespace.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: r.s.withDefaultState(in.Filter, r.personal), Order: order, Page: in.Page, Columns: namespaceColumns(), Skip: in.Skip}, nil
}

// isGlobalRows is the table as the change of is_global sees it: standard.Edit with the
// operations and the statement of that change.
type isGlobalRows struct {
	namespaceRows
}

func (isGlobalRows) Ops() standard.Ops {
	return standard.Ops{
		Update:            registrynamespace.UpdateIsGlobalOperation(),
		PartialBulkUpdate: registrynamespace.PartialBulkUpdateIsGlobalOperation(),
	}
}

func (r isGlobalRows) UpdateRow(id entity.ContainerRegistryNamespaceID, in registrynamespace.IsGlobalInput) row.Updater[registrynamespace.Namespace] {
	return isGlobalSpec{q: r.s.q, id: id, in: in, public: r.s.public}
}
