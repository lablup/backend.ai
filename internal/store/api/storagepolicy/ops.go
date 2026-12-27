package storagepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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
// permissions are replaced as a whole. UPDATE on the policy is enough, and an update that sets
// is_user_default or is_project_default needs the superadmin besides. A policy that gets a mark
// takes it from the former holder in the same transaction.
func (s *Store) Update(ctx context.Context, id entity.StoragePolicyID, in storagepolicy.UpdateInput) (storagepolicy.StoragePolicy, error) {
	return pipeline.Write(ctx, s.std.Pipeline, &updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update. It is the standard update with the superadmin gate of the
// default marks in References. The audit entry names the policies that lost a mark.
type updateWrite struct {
	s       *Store
	id      entity.StoragePolicyID
	in      storagepolicy.UpdateInput
	cleared []entity.RuntimeID
}

func (w *updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: storagepolicy.UpdateOperation(), ID: w.id.Runtime()}
}

func (w *updateWrite) References() []rbac.Requirement {
	if !w.in.SetsDefault() {
		return nil
	}
	return []rbac.Requirement{rbac.SuperadminRequirement{Op: storagepolicy.SetDefaultOperation()}}
}

func (w *updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (storagepolicy.StoragePolicy, error) {
	w.cleared = nil
	if err := w.in.Validate(); err != nil {
		return storagepolicy.StoragePolicy{}, err
	}
	if w.in.IsEmpty() {
		return w.s.rows.Read(ctx, tx, w.id, errcode.Update)
	}
	if w.in.SetsDefault() {
		if err := w.s.lockDefault(ctx, tx); err != nil {
			return storagepolicy.StoragePolicy{}, err
		}
	}
	u, err := row.Update(ctx, tx, updateSpec{q: w.s.q, id: w.id, in: w.in, cleared: &w.cleared})
	if err != nil {
		return storagepolicy.StoragePolicy{}, err
	}
	if u.Change == row.Missing {
		return storagepolicy.StoragePolicy{}, errcode.NewEntity(storagepolicy.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

func (w *updateWrite) AuditTargets(storagepolicy.StoragePolicy) []entity.RuntimeID { return w.cleared }

// PartialBulkUpdate updates each storage policy of items. An item that fails is in Failed and
// does not undo the others. An item that sets is_user_default or is_project_default is invalid
// input: a bulk write has no References, so the marks are set by Update.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []storagepolicy.UpdateItem) (query.Partial[entity.StoragePolicyID, storagepolicy.StoragePolicy], error) {
	if err := storagepolicy.ValidateBulkItems(items); err != nil {
		return query.Partial[entity.StoragePolicyID, storagepolicy.StoragePolicy]{}, err
	}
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
