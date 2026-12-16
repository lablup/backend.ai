package artifactregistrystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// registryRows is the artifact_registries table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Immediate and standard.Searchable. The table has no
// state, so it has no soft delete, restore or purge request.
type registryRows struct {
	s *Store
}

func (registryRows) Type() entity.Type { return artifactregistry.Type() }

func (registryRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               artifactregistry.GetOperation(),
		Update:            artifactregistry.UpdateOperation(),
		Purge:             artifactregistry.PurgeOperation(),
		BulkGet:           artifactregistry.BulkGetOperation(),
		PartialBulkUpdate: artifactregistry.PartialBulkUpdateOperation(),
		PartialBulkPurge:  artifactregistry.PartialBulkPurgeOperation(),
	}
}

func (registryRows) ValidateIDs(op errcode.Operation, ids []entity.ArtifactRegistryID) error {
	return artifactregistry.ValidateBulkIDs(op, ids)
}

func (r registryRows) Read(ctx context.Context, tx pgx.Tx, id entity.ArtifactRegistryID, op errcode.Operation) (artifactregistry.Registry, error) {
	got, err := r.s.q.GetArtifactRegistry(ctx, tx, id)
	if err != nil {
		return artifactregistry.Registry{}, db.TranslateError(err, artifactregistry.Type(), op)
	}
	return toRegistry(got)
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r registryRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ArtifactRegistryID, op errcode.Operation) (artifactregistry.Registry, error) {
	got, err := r.s.q.LockArtifactRegistry(ctx, tx, id)
	if err != nil {
		return artifactregistry.Registry{}, db.TranslateError(err, artifactregistry.Type(), op)
	}
	return toRegistry(got)
}

func (r registryRows) PurgeRow(id entity.ArtifactRegistryID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (registryRows) Updatable(artifactregistry.Registry) error { return nil }

func (r registryRows) UpdateRow(id entity.ArtifactRegistryID, in artifactregistry.UpdateInput) row.Updater[artifactregistry.Registry] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (registryRows) SearchOp() rbac.GlobalOp { return artifactregistry.SearchOperation() }

func (r registryRows) Searcher() *search.Searcher[artifactregistry.Registry] { return r.s.searcher }

func (r registryRows) SearchQuery(in artifactregistry.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: r.s.filterCond(in.Filter), Order: order, Page: in.Page, Columns: registryColumns(), Skip: in.Skip}, nil
}
