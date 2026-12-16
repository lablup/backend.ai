package sessiongroupstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/sessiongroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
}

// Store runs the operations of the session group entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     sessionGroupRows
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[sessiongroup.SessionGroup]
	orders   search.OrderMap[sessiongroup.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("session group store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("session group store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("session group store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("session group store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("session group store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.SessionGroups,
		Entity:    sessiongroup.Type(),
		ID:        schema.SessionGroupsID,
		CreatedAt: schema.SessionGroupsCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.ProjectKind{}.Type(): schema.SessionGroupsProjectID,
			entity.UserKind{}.Type():    schema.SessionGroupsOwnerUserID,
		},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[sessiongroup.OrderField]{
			sessiongroup.OrderCreatedAt: search.Col(schema.SessionGroupsCreatedAt),
			sessiongroup.OrderUpdatedAt: search.Col(schema.SessionGroupsUpdatedAt),
		},
	}
	s.rows = sessionGroupRows{s: s}
	return s, nil
}

// groupRow is the columns of a session group and whether a replica group owns it, as the
// statements of the store answer them.
type groupRow struct {
	ID          entity.SessionGroupID
	ProjectID   entity.ProjectID
	DomainID    entity.DomainID
	OwnerUserID entity.UserID
	Direction   string
	Enforcement string
	CreatedAt   pgtype.Timestamptz
	UpdatedAt   pgtype.Timestamptz
	DeletedAt   pgtype.Timestamptz
	Owned       bool
}

func (r groupRow) group() sessiongroup.SessionGroup {
	g := sessiongroup.SessionGroup{
		ID: r.ID, ProjectID: r.ProjectID, DomainID: r.DomainID, OwnerUserID: r.OwnerUserID,
		Direction: sessiongroup.Direction(r.Direction), Enforcement: sessiongroup.Enforcement(r.Enforcement),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.DeletedAt.Valid {
		t := r.DeletedAt.Time
		g.DeletedAt = &t
	}
	return g
}

func fromGet(r sqlgen.GetSessionGroupRow) groupRow {
	return groupRow{r.ID, r.ProjectID, r.DomainID, r.OwnerUserID, r.PlacementDirection, r.PlacementEnforcement, r.CreatedAt, r.UpdatedAt, r.DeletedAt, r.OwnedByReplicaGroup}
}

func fromCreate(r sqlgen.CreateSessionGroupRow) groupRow {
	return groupRow{r.ID, r.ProjectID, r.DomainID, r.OwnerUserID, r.PlacementDirection, r.PlacementEnforcement, r.CreatedAt, r.UpdatedAt, r.DeletedAt, false}
}

func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SessionGroupsID, schema.SessionGroupsProjectID, schema.SessionGroupsOwnerUserID,
		schema.SessionGroupsPlacementDirection, schema.SessionGroupsPlacementEnforcement,
		schema.SessionGroupsCreatedAt, schema.SessionGroupsUpdatedAt, schema.SessionGroupsDeletedAt,
	}
}

// scanner reads a row of session_groups.
type scanner struct{}

func (scanner) Scan(r search.Row) (sessiongroup.SessionGroup, error) {
	var g sessiongroup.SessionGroup
	var direction, enforcement string
	if err := r.Scan(&g.ID, &g.ProjectID, &g.OwnerUserID, &direction, &enforcement, &g.CreatedAt, &g.UpdatedAt, &g.DeletedAt); err != nil {
		return sessiongroup.SessionGroup{}, err
	}
	g.Direction = sessiongroup.Direction(direction)
	g.Enforcement = sessiongroup.Enforcement(enforcement)
	return g, nil
}

// fill sets the domain of each group, read from its project in one statement.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, items []sessiongroup.SessionGroup) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, g := range items {
		ids[i] = g.ProjectID.UUID()
	}
	rows, err := s.q.DomainsOfProjects(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, sessiongroup.Type(), errcode.Search)
	}
	byProject := make(map[entity.ProjectID]entity.DomainID, len(rows))
	for _, r := range rows {
		byProject[r.ID] = r.DomainID
	}
	for i := range items {
		items[i].DomainID = byProject[items[i].ProjectID]
	}
	return nil
}
