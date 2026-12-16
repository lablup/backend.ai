package resourcepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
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
// the policy. The name does not change.
func (s *Store) Update(ctx context.Context, id entity.ResourcePolicyID, in resourcepolicy.UpdateInput) (resourcepolicy.ResourcePolicy, error) {
	return standard.Update(ctx, s.std, s.rows, resourcepolicy.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each resource policy of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []resourcepolicy.UpdateItem) (query.Partial[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy], error) {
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
