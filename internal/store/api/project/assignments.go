package projectstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/project/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ResourceGroupAssignmentLists reads the resource group assignments of each project of ids, by
// resource group. The permission is asked of each project (READ) and of the resource group of each
// assignment: a project that may not be read is in Failed, and an assignment whose resource group
// may not be read is left out. A read records no audit entry.
func (s *Store) ResourceGroupAssignmentLists(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, resourcegroup.ProjectAssignmentList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, &assignmentLists{s: s, ids: ids})
}

// assignmentLists is the read of ResourceGroupAssignmentLists. Targets reads the rows and Read
// keeps the ones whose resource group is readable.
type assignmentLists struct {
	s    *Store
	ids  []entity.ProjectID
	rows []sqlgen.ProjectResourceGroupAssignment
}

func (assignmentLists) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: project.BulkGetOperation()}
}

func (assignmentLists) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (l *assignmentLists) Parents() []entity.ProjectID { return l.ids }

func (l *assignmentLists) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ProjectID) ([]entity.RuntimeID, error) {
	rows, err := l.list(ctx, tx, parents)
	if err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		out[i] = r.ResourceGroupID.Runtime()
	}
	return out, nil
}

func (l *assignmentLists) list(ctx context.Context, tx pgx.Tx, parents []entity.ProjectID) ([]sqlgen.ProjectResourceGroupAssignment, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	rows, err := l.s.q.ListProjectResourceGroupAssignmentsOf(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), errcode.Read)
	}
	l.rows = rows
	return rows, nil
}

func (l *assignmentLists) Read(ctx context.Context, tx pgx.Tx, parents []entity.ProjectID, readable pipeline.Readable) ([]resourcegroup.ProjectAssignmentList, error) {
	if l.rows == nil {
		if _, err := l.list(ctx, tx, parents); err != nil {
			return nil, err
		}
	}
	ok := func(entity.ResourceGroupID) bool { return true }
	if !readable.All {
		set := make(map[entity.RuntimeID]bool, len(readable.IDs))
		for _, id := range readable.IDs {
			set[id] = true
		}
		ok = func(id entity.ResourceGroupID) bool { return set[id.Runtime()] }
	}
	out := make([]resourcegroup.ProjectAssignmentList, len(parents))
	at := make(map[entity.ProjectID]int, len(parents))
	for i, p := range parents {
		at[p] = i
		out[i] = resourcegroup.ProjectAssignmentList{ProjectID: p, Items: []resourcegroup.ProjectAssignment{}}
	}
	for _, r := range l.rows {
		i, found := at[r.ProjectID]
		if !found || !ok(r.ResourceGroupID) {
			continue
		}
		out[i].Items = append(out[i].Items, resourcegroup.ProjectAssignment{
			ScopeID: r.ProjectID, ResourceGroupID: r.ResourceGroupID, ResourcePolicyID: r.ResourcePolicyID,
			SessionProfileID: r.SessionProfileID, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		})
	}
	return out, nil
}
