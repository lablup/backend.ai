package imagestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// imageRows is the images table as the standard operations see it: standard.Lifetime,
// standard.Edit, standard.Searchable and standard.BulkRows. It is a standard.Filler: the resource limits of the
// images of a page come from one more statement.
type imageRows struct {
	s *Store
}

func (imageRows) Type() entity.Type { return image.EntityType() }

func (imageRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   image.GetOperation(),
		Update:                image.UpdateOperation(),
		SoftDelete:            image.SoftDeleteOperation(),
		Restore:               image.RestoreOperation(),
		Purge:                 image.PurgeOperation(),
		BulkGet:               image.BulkGetOperation(),
		PartialBulkUpdate:     image.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: image.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    image.PartialBulkRestoreOperation(),
		PartialBulkPurge:      image.PartialBulkPurgeOperation(),
	}
}

func (imageRows) ValidateIDs(op errcode.Operation, ids []entity.ImageID) error {
	return image.ValidateBulkIDs(op, ids)
}

func (r imageRows) Read(ctx context.Context, tx pgx.Tx, id entity.ImageID, op errcode.Operation) (image.Image, error) {
	return r.s.get(ctx, tx, id, op)
}

// ReadMany reads the images of ids with one statement for each table.
func (r imageRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []entity.ImageID, op errcode.Operation) (map[entity.ImageID]image.Image, error) {
	return r.s.getMany(ctx, tx, ids, op)
}

func (imageRows) Updatable(cur image.Image) error {
	return image.CheckUpdatable(cur.State, cur.DesiredState)
}

func (r imageRows) UpdateRow(id entity.ImageID, in image.UpdateInput) row.Updater[image.Image] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r imageRows) SoftDeleteRow(id entity.ImageID) row.Updater[image.Image] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.SoftDelete, statement: softDeleteStatement{},
		guards: []row.Guard{notPurged{s: r.s, id: id, op: errcode.SoftDelete, conflict: image.Conflicts().SoftDelete()}}}
}

func (r imageRows) RestoreRow(id entity.ImageID) row.Updater[image.Image] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Restore, statement: restoreStatement{},
		guards: []row.Guard{
			notPurged{s: r.s, id: id, op: errcode.Restore, conflict: image.Conflicts().Restore()},
			namespaceReady{s: r.s, id: id},
		}}
}

func (r imageRows) RequestPurgeRow(id entity.ImageID) row.PurgeRequester[image.Image] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Purge, statement: purgeRequestStatement{},
		guards: []row.Guard{purgeAccepted{s: r.s, id: id}}}
}

func (imageRows) SearchOp() rbac.GlobalOp { return image.SearchOperation() }

func (r imageRows) Searcher() *search.Searcher[image.Image] { return r.s.searcher }

func (r imageRows) SearchQuery(in image.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (r imageRows) Fill(ctx context.Context, tx pgx.Tx, items []image.Image) error {
	return r.s.fillLimits(ctx, tx, items)
}
