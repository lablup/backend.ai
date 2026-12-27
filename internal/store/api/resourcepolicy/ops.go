package resourcepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a resource policy with the rows of its slot limits and its permission graph
// node in the global scope. The gate is the global CREATE. A name that exists is a conflict.
func (s *Store) Create(ctx context.Context, in resourcepolicy.CreateInput) (resourcepolicy.ResourcePolicy, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in resourcepolicy.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourcepolicy.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcepolicy.ResourcePolicy, error) {
	if err := w.in.Validate(); err != nil {
		return resourcepolicy.ResourcePolicy{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec(w))
}

func (createWrite) AuditTargets(v resourcepolicy.ResourcePolicy) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a resource policy with its slot limits, read from the primary. A read records
// no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ResourcePolicyID) (resourcepolicy.ResourcePolicy, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each resource policy of ids. One the acting user cannot read or that does not
// exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ResourcePolicyID) (query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays. A list of slots replaces the list of
// the policy. The name does not change. UPDATE on the policy is enough, and an update that sets
// is_user_default or is_project_default needs the superadmin besides. A policy that gets a mark
// takes it from the former holder in the same transaction.
func (s *Store) Update(ctx context.Context, id entity.ResourcePolicyID, in resourcepolicy.UpdateInput) (resourcepolicy.ResourcePolicy, error) {
	return pipeline.Write(ctx, s.std.Pipeline, &updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update. It is the standard update with the superadmin gate of the
// default marks in References. The audit entry names the policies that lost a mark.
type updateWrite struct {
	s       *Store
	id      entity.ResourcePolicyID
	in      resourcepolicy.UpdateInput
	cleared []entity.RuntimeID
}

func (w *updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: resourcepolicy.UpdateOperation(), ID: w.id.Runtime()}
}

func (w *updateWrite) References() []rbac.Requirement {
	if !w.in.SetsDefault() {
		return nil
	}
	return []rbac.Requirement{rbac.SuperadminRequirement{Op: resourcepolicy.SetDefaultOperation()}}
}

func (w *updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcepolicy.ResourcePolicy, error) {
	w.cleared = nil
	if err := w.in.Validate(); err != nil {
		return resourcepolicy.ResourcePolicy{}, err
	}
	if w.in.IsEmpty() {
		return w.s.rows.Read(ctx, tx, w.id, errcode.Update)
	}
	if w.in.SetsDefault() {
		if err := w.s.lockDefault(ctx, tx); err != nil {
			return resourcepolicy.ResourcePolicy{}, err
		}
	}
	u, err := row.Update(ctx, tx, updateSpec{s: w.s, id: w.id, in: w.in, cleared: &w.cleared})
	if err != nil {
		return resourcepolicy.ResourcePolicy{}, err
	}
	if u.Change == row.Missing {
		return resourcepolicy.ResourcePolicy{}, errcode.NewEntity(resourcepolicy.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

func (w *updateWrite) AuditTargets(resourcepolicy.ResourcePolicy) []entity.RuntimeID {
	return w.cleared
}

// PartialBulkUpdate updates each resource policy of items. An item that fails is in Failed and
// does not undo the others. An item that sets is_user_default or is_project_default is invalid
// input: a bulk write has no References, so the marks are set by Update.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []resourcepolicy.UpdateItem) (query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy], error) {
	if err := resourcepolicy.ValidateBulkItems(items); err != nil {
		return query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]{}, err
	}
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. A
// user, a project or a domain that names the policy makes it a conflict.
func (s *Store) Purge(ctx context.Context, id entity.ResourcePolicyID) (resourcepolicy.ResourcePolicy, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ResourcePolicyID) (query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
