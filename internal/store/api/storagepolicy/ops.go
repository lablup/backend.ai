package storagepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a storage policy and its permission graph node in the global scope. The gate
// is the global CREATE. A taken name is a conflict.
func (s *Store) Create(ctx context.Context, in storagepolicy.CreateInput) (storagepolicy.StoragePolicy, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in storagepolicy.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: storagepolicy.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (storagepolicy.StoragePolicy, error) {
	if err := w.in.Validate(); err != nil {
		return storagepolicy.StoragePolicy{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, global: w.s.global})
}

func (createWrite) AuditTargets(v storagepolicy.StoragePolicy) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a storage policy, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.StoragePolicyID) (storagepolicy.StoragePolicy, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each storage policy of ids. One the acting user cannot read or that does not
// exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.StoragePolicyID) (query.Partial[entity.StoragePolicyID, storagepolicy.StoragePolicy], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays, a null limit is cleared and the
// permissions are replaced as a whole.
func (s *Store) Update(ctx context.Context, id entity.StoragePolicyID, in storagepolicy.UpdateInput) (storagepolicy.StoragePolicy, error) {
	return standard.Update(ctx, s.std, s.rows, storagepolicy.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each storage policy of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []storagepolicy.UpdateItem) (query.Partial[entity.StoragePolicyID, storagepolicy.StoragePolicy], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. A
// user, a project, a domain or an assignment that names it is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.StoragePolicyID) (storagepolicy.StoragePolicy, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.StoragePolicyID) (query.Partial[entity.StoragePolicyID, storagepolicy.StoragePolicy], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
