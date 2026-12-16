package networkstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// networkRows is the networks table as the standard operations see it: standard.Lifetime,
// standard.Edit, standard.Searchable and standard.Filler. The table has no soft delete, so
// Ops names none and SoftDeleteRow and RestoreRow are not reachable.
type networkRows struct {
	s *Store
}

func (networkRows) Type() entity.Type { return network.Type() }

func (networkRows) Ops() standard.Ops {
	return standard.Ops{
		Get:              network.GetOperation(),
		Update:           network.UpdateOperation(),
		Purge:            network.PurgeOperation(),
		BulkGet:          network.BulkGetOperation(),
		PartialBulkPurge: network.PartialBulkPurgeOperation(),
	}
}

func (networkRows) ValidateIDs(op errcode.Operation, ids []entity.NetworkID) error {
	return network.ValidateBulkIDs(op, ids)
}

func (r networkRows) Read(ctx context.Context, tx pgx.Tx, id entity.NetworkID, op errcode.Operation) (network.Network, error) {
	got, err := r.s.q.GetNetwork(ctx, tx, id)
	if err != nil {
		return network.Network{}, db.TranslateError(err, network.Type(), op)
	}
	return toNetwork(got), nil
}

func (networkRows) Updatable(cur network.Network) error {
	return network.CheckUpdatable(cur.DesiredState)
}

func (r networkRows) UpdateRow(id entity.NetworkID, in network.UpdateInput) row.Updater[network.Network] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (networkRows) SoftDeleteRow(id entity.NetworkID) row.Updater[network.Network] {
	return noSpec{op: errcode.SoftDelete}
}

func (networkRows) RestoreRow(id entity.NetworkID) row.Updater[network.Network] {
	return noSpec{op: errcode.Restore}
}

func (r networkRows) RequestPurgeRow(id entity.NetworkID) row.PurgeRequester[network.Network] {
	return purgeSpec{s: r.s, id: id}
}

func (networkRows) SearchOp() rbac.GlobalOp { return network.SearchOperation() }

func (r networkRows) Searcher() *search.Searcher[network.Network] { return r.s.searcher }

func (r networkRows) SearchQuery(in network.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// Fill sets the domain of the networks of a page.
func (r networkRows) Fill(ctx context.Context, tx pgx.Tx, items []network.Network) error {
	return r.s.fill(ctx, tx, items)
}
