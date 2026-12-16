package entitysharestore

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/entityshare/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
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

// Store runs the operations of the entity share. Build it with New.
type Store struct {
	env      pipeline.Env
	graph    *graph.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[entityshare.EntityShare]
	orders   search.OrderMap[entityshare.OrderField]
	now      func() time.Time
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("entity share store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("entity share store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("entity share store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("entity share store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("entity share store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.EntityShares,
		Entity:    entityshare.Type(),
		ID:        schema.EntitySharesID,
		CreatedAt: schema.EntitySharesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		graph:    d.Graph,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[entityshare.OrderField]{
			entityshare.OrderCreatedAt: search.Col(schema.EntitySharesCreatedAt),
			entityshare.OrderUpdatedAt: search.Col(schema.EntitySharesUpdatedAt),
		},
		now: time.Now,
	}, nil
}

// columns are the columns scanner reads, in order.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.EntitySharesID, schema.EntitySharesSharerUserID, schema.EntitySharesRecipientEntityType,
		schema.EntitySharesRecipientEntityID, schema.EntitySharesRecipientEmail, schema.EntitySharesTargetEntityType,
		schema.EntitySharesTargetEntityID, schema.EntitySharesPermissionCap, schema.EntitySharesExpiresAt,
		schema.EntitySharesStatus, schema.EntitySharesCreatedAt, schema.EntitySharesUpdatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (entityshare.EntityShare, error) {
	var row sqlgen.EntityShare
	err := r.Scan(
		&row.ID, &row.SharerUserID, &row.RecipientEntityType, &row.RecipientEntityID, &row.RecipientEmail,
		&row.TargetEntityType, &row.TargetEntityID, &row.PermissionCap, &row.ExpiresAt, &row.Status,
		&row.CreatedAt, &row.UpdatedAt,
	)
	if err != nil {
		return entityshare.EntityShare{}, err
	}
	return shareOf(row), nil
}

func shareOf(r sqlgen.EntityShare) entityshare.EntityShare {
	s := entityshare.EntityShare{
		ID:           r.ID,
		Target:       entity.RuntimeID{Type: entity.Type(r.TargetEntityType), UUID: r.TargetEntityID},
		SharerUserID: r.SharerUserID,
		Status:       entityshare.Status(r.Status),
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}
	if r.RecipientEntityType.Valid && r.RecipientEntityID.Valid {
		id := entity.RuntimeID{Type: entity.Type(r.RecipientEntityType.String), UUID: r.RecipientEntityID.UUID}
		s.Recipient = &id
	}
	if r.RecipientEmail.Valid {
		s.RecipientEmail = &r.RecipientEmail.String
	}
	if r.PermissionCap.Valid {
		c := rbac.Permission(r.PermissionCap.Int16)
		s.Cap = &c
	}
	if r.ExpiresAt.Valid {
		t := r.ExpiresAt.Time
		s.ExpiresAt = &t
	}
	return s
}

func capValue(c *rbac.Permission) pgtype.Int2 {
	if c == nil {
		return pgtype.Int2{}
	}
	return pgtype.Int2{Int16: int16(*c), Valid: true}
}

func timeValue(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }

func textValue(v string) pgtype.Text { return pgtype.Text{String: v, Valid: true} }
