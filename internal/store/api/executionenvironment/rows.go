package executionenvironmentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// executionEnvironmentRows is the execution environment table as the standard operations see it:
// standard.Rows, standard.Edit and standard.Searchable. The table has no state, so it has no
// soft delete, restore or purge request.
type executionEnvironmentRows struct {
	s *Store
}

func (executionEnvironmentRows) Type() entity.Type { return executionenvironment.Type() }

func (executionEnvironmentRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               executionenvironment.GetOperation(),
		Update:            executionenvironment.UpdateOperation(),
		Purge:             executionenvironment.PurgeOperation(),
		BulkGet:           executionenvironment.BulkGetOperation(),
		PartialBulkUpdate: executionenvironment.PartialBulkUpdateOperation(),
		PartialBulkPurge:  executionenvironment.PartialBulkPurgeOperation(),
	}
}

func (executionEnvironmentRows) ValidateIDs(op errcode.Operation, ids []entity.ExecutionEnvironmentID) error {
	return executionenvironment.ValidateBulkIDs(op, ids)
}

func (r executionEnvironmentRows) Read(ctx context.Context, tx pgx.Tx, id entity.ExecutionEnvironmentID, op errcode.Operation) (executionenvironment.ExecutionEnvironment, error) {
	got, err := r.s.q.GetExecutionEnvironment(ctx, tx, id)
	if err != nil {
		return executionenvironment.ExecutionEnvironment{}, db.TranslateError(err, executionenvironment.Type(), op)
	}
	return toExecutionEnvironment(got)
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r executionEnvironmentRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ExecutionEnvironmentID, op errcode.Operation) (executionenvironment.ExecutionEnvironment, error) {
	got, err := r.s.q.LockExecutionEnvironment(ctx, tx, id)
	if err != nil {
		return executionenvironment.ExecutionEnvironment{}, db.TranslateError(err, executionenvironment.Type(), op)
	}
	return toExecutionEnvironment(got)
}

func (r executionEnvironmentRows) PurgeRow(id entity.ExecutionEnvironmentID) row.Purger {
	return purgeSpec{q: r.s.q, groups: r.s.groups, id: id}
}

func (executionEnvironmentRows) Updatable(executionenvironment.ExecutionEnvironment) error {
	return nil
}

func (r executionEnvironmentRows) UpdateRow(id entity.ExecutionEnvironmentID, in executionenvironment.UpdateInput) row.Updater[executionenvironment.ExecutionEnvironment] {
	return updateSpec{q: r.s.q, groups: r.s.groups, id: id, in: in}
}

func (executionEnvironmentRows) SearchOp() rbac.GlobalOp {
	return executionenvironment.SearchOperation()
}

func (r executionEnvironmentRows) Searcher() *search.Searcher[executionenvironment.ExecutionEnvironment] {
	return r.s.searcher
}

func (r executionEnvironmentRows) SearchQuery(in executionenvironment.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
