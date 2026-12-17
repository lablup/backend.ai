package executionenvironmentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an execution environment with its permission graph node in the global scope. The
// gate is the global CREATE. A taken name is a conflict.
func (s *Store) Create(ctx context.Context, in executionenvironment.CreateInput) (executionenvironment.ExecutionEnvironment, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in executionenvironment.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: executionenvironment.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (executionenvironment.ExecutionEnvironment, error) {
	if err := w.in.Validate(); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, global: w.s.global})
}

func (createWrite) AuditTargets(v executionenvironment.ExecutionEnvironment) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns an execution environment, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ExecutionEnvironmentID) (executionenvironment.ExecutionEnvironment, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each execution environment of ids. One the acting user cannot read or that does
// not exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ExecutionEnvironmentID) (query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays and the CA bundle and the node pool label are cleared by null.
func (s *Store) Update(ctx context.Context, id entity.ExecutionEnvironmentID, in executionenvironment.UpdateInput) (executionenvironment.ExecutionEnvironment, error) {
	return standard.Update(ctx, s.std, s.rows, executionenvironment.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each execution environment of items. An item that fails is in Failed
// and does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []executionenvironment.UpdateItem) (query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was.
func (s *Store) Purge(ctx context.Context, id entity.ExecutionEnvironmentID) (executionenvironment.ExecutionEnvironment, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ExecutionEnvironmentID) (query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
