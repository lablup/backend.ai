package projectstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/project/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// projectRows is the projects table as the standard operations see it: standard.Lifetime,
// standard.Edit, standard.Searchable and standard.BulkRows.
type projectRows struct {
	s *Store
}

func (projectRows) Type() entity.Type { return project.Type() }

func (projectRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   project.GetOperation(),
		Update:                project.UpdateOperation(),
		SoftDelete:            project.SoftDeleteOperation(),
		Restore:               project.RestoreOperation(),
		Purge:                 project.PurgeOperation(),
		BulkGet:               project.BulkGetOperation(),
		PartialBulkUpdate:     project.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: project.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    project.PartialBulkRestoreOperation(),
		PartialBulkPurge:      project.PartialBulkPurgeOperation(),
	}
}

func (projectRows) ValidateIDs(op errcode.Operation, ids []entity.ProjectID) error {
	return project.ValidateBulkIDs(op, ids)
}

func (r projectRows) Read(ctx context.Context, tx pgx.Tx, id entity.ProjectID, op errcode.Operation) (project.Project, error) {
	got, err := r.s.q.GetProject(ctx, tx, id)
	if err != nil {
		return project.Project{}, db.TranslateError(err, project.Type(), op)
	}
	return toProject(got), nil
}

// ReadMany reads the projects of ids in one statement.
func (r projectRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []entity.ProjectID, op errcode.Operation) (map[entity.ProjectID]project.Project, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListProjectsByID(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, project.Type(), op)
	}
	out := make(map[entity.ProjectID]project.Project, len(rows))
	for _, got := range rows {
		out[got.ID] = toProject(sqlgen.GetProjectRow(got))
	}
	return out, nil
}

func (projectRows) Updatable(cur project.Project) error {
	return project.CheckUpdatable(cur.State, cur.DesiredState)
}

func (r projectRows) UpdateRow(id entity.ProjectID, in project.UpdateInput) row.Updater[project.Project] {
	return updateSpec{q: r.s.q, id: id, in: in, graph: r.s.graph}
}

func (r projectRows) SoftDeleteRow(id entity.ProjectID) row.Updater[project.Project] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.SoftDelete, statement: softDeleteStatement{}}
}

func (r projectRows) RestoreRow(id entity.ProjectID) row.Updater[project.Project] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.Restore, statement: restoreStatement{}}
}

func (r projectRows) RequestPurgeRow(id entity.ProjectID) row.PurgeRequester[project.Project] {
	return lifetimeSpec{q: r.s.q, id: id, op: errcode.Purge, statement: purgeRequestStatement{}}
}

func (projectRows) SearchOp() rbac.GlobalOp { return project.SearchOperation() }

func (r projectRows) Searcher() *search.Searcher[project.Project] { return r.s.searcher }

func (r projectRows) SearchQuery(in project.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: r.s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}
