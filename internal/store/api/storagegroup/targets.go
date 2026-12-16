package storagegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// userTarget is a user whose assignments a replace writes.
type userTarget struct{ id entity.UserID }

func (userTarget) kind() string { return "user" }

func (t userTarget) scope() entity.RuntimeID { return t.id.Runtime() }

func (t userTarget) lock(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]entity.RuntimeID, bool, error) {
	row, found, err := db.Optional(q.LockUser(ctx, tx, t.id))
	if err != nil || !found {
		return nil, found, err
	}
	direct := []entity.RuntimeID{row.StoragePolicyID.Runtime()}
	return appendProfile(direct, row.StorageProfileID), true, nil
}

func (t userTarget) list(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]storagegroup.Assignment, error) {
	rows, err := q.ListUserStorageGroupAssignments(ctx, tx, t.id)
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.Assignment, len(rows))
	for i, r := range rows {
		out[i] = storagegroup.Assignment{
			StorageGroupID: r.StorageGroupID, StoragePolicyID: r.StoragePolicyID, StorageProfileID: r.StorageProfileID,
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}
	}
	return out, nil
}

func (t userTarget) upsert(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, in storagegroup.AssignmentInput) error {
	return q.UpsertUserStorageGroupAssignment(ctx, tx, sqlgen.UpsertUserStorageGroupAssignmentParams{
		UserID: t.id, StorageGroupID: in.StorageGroupID, StoragePolicyID: in.StoragePolicyID, StorageProfileID: in.StorageProfileID,
	})
}

func (t userTarget) deleteExcept(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, keep []uuid.UUID) error {
	_, err := q.DeleteUserStorageGroupAssignmentsExcept(ctx, tx, sqlgen.DeleteUserStorageGroupAssignmentsExceptParams{UserID: t.id, Keep: keep})
	return err
}

// projectTarget is a project whose assignments a replace writes.
type projectTarget struct{ id entity.ProjectID }

func (projectTarget) kind() string { return "project" }

func (t projectTarget) scope() entity.RuntimeID { return t.id.Runtime() }

func (t projectTarget) lock(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]entity.RuntimeID, bool, error) {
	row, found, err := db.Optional(q.LockProject(ctx, tx, t.id))
	if err != nil || !found {
		return nil, found, err
	}
	return appendProfile(appendPolicy(nil, row.StoragePolicyID), row.StorageProfileID), true, nil
}

func (t projectTarget) list(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]storagegroup.Assignment, error) {
	rows, err := q.ListProjectStorageGroupAssignments(ctx, tx, t.id)
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.Assignment, len(rows))
	for i, r := range rows {
		out[i] = storagegroup.Assignment{
			StorageGroupID: r.StorageGroupID, StoragePolicyID: r.StoragePolicyID, StorageProfileID: r.StorageProfileID,
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}
	}
	return out, nil
}

func (t projectTarget) upsert(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, in storagegroup.AssignmentInput) error {
	return q.UpsertProjectStorageGroupAssignment(ctx, tx, sqlgen.UpsertProjectStorageGroupAssignmentParams{
		ProjectID: t.id, StorageGroupID: in.StorageGroupID, StoragePolicyID: in.StoragePolicyID, StorageProfileID: in.StorageProfileID,
	})
}

func (t projectTarget) deleteExcept(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, keep []uuid.UUID) error {
	_, err := q.DeleteProjectStorageGroupAssignmentsExcept(ctx, tx, sqlgen.DeleteProjectStorageGroupAssignmentsExceptParams{ProjectID: t.id, Keep: keep})
	return err
}

// domainTarget is a domain whose assignments a replace writes.
type domainTarget struct{ id entity.DomainID }

func (domainTarget) kind() string { return "domain" }

func (t domainTarget) scope() entity.RuntimeID { return t.id.Runtime() }

func (t domainTarget) lock(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]entity.RuntimeID, bool, error) {
	row, found, err := db.Optional(q.LockDomain(ctx, tx, t.id))
	if err != nil || !found {
		return nil, found, err
	}
	return appendProfile(appendPolicy(nil, row.StoragePolicyID), row.StorageProfileID), true, nil
}

func (t domainTarget) list(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx) ([]storagegroup.Assignment, error) {
	rows, err := q.ListDomainStorageGroupAssignments(ctx, tx, t.id)
	if err != nil {
		return nil, err
	}
	out := make([]storagegroup.Assignment, len(rows))
	for i, r := range rows {
		out[i] = storagegroup.Assignment{
			StorageGroupID: r.StorageGroupID, StoragePolicyID: r.StoragePolicyID, StorageProfileID: r.StorageProfileID,
			CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		}
	}
	return out, nil
}

func (t domainTarget) upsert(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, in storagegroup.AssignmentInput) error {
	return q.UpsertDomainStorageGroupAssignment(ctx, tx, sqlgen.UpsertDomainStorageGroupAssignmentParams{
		DomainID: t.id, StorageGroupID: in.StorageGroupID, StoragePolicyID: in.StoragePolicyID, StorageProfileID: in.StorageProfileID,
	})
}

func (t domainTarget) deleteExcept(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, keep []uuid.UUID) error {
	_, err := q.DeleteDomainStorageGroupAssignmentsExcept(ctx, tx, sqlgen.DeleteDomainStorageGroupAssignmentsExceptParams{DomainID: t.id, Keep: keep})
	return err
}

func appendPolicy(out []entity.RuntimeID, id *entity.StoragePolicyID) []entity.RuntimeID {
	if id == nil {
		return out
	}
	return append(out, id.Runtime())
}

func appendProfile(out []entity.RuntimeID, id *entity.StorageProfileID) []entity.RuntimeID {
	if id == nil {
		return out
	}
	return append(out, id.Runtime())
}
