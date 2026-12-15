package entitylabelstore

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/entitylabel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ownerColumn is the column that holds the owner of a label, typed as the owner for the
// partitioned search.
const ownerColumn = schema.Col[entitylabel.Owner](schema.EntityLabelsEntityID)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the operations of the labels. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[entitylabel.Label]
	orders   search.OrderMap[entitylabel.OrderField]
}

// New returns the Store. It builds the search spec and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("entity label store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("entity label store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("entity label store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("entity label store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.EntityLabels,
		Entity:    entity.EntityLabelKind{}.FieldType(),
		ID:        schema.EntityLabelsID,
		CreatedAt: schema.EntityLabelsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, labelScanner{}),
		orders: search.OrderMap[entitylabel.OrderField]{
			entitylabel.OrderCreatedAt: search.Col(schema.EntityLabelsCreatedAt),
			entitylabel.OrderKey:       search.Col(schema.EntityLabelsKey),
			entitylabel.OrderValue:     search.Col(schema.EntityLabelsValue),
		},
	}, nil
}

// Lists is the answer of the list of the labels under several owners: one page for each owner
// the acting user may read, and the owners it may not in Failed.
type Lists = query.Partial[entitylabel.Owner, entitylabel.List]

// List reads one page of the labels under each owner of in.Owners in one statement: the
// filter, the order, the page and the skip apply to each owner on its own. The permission
// is the READ of each owner, and an owner the acting user may not read is in Failed with
// Forbidden. An owner with no label has an empty page. It reads from the standby when the
// standby replayed the write positions of the request and records no audit entry.
func (s *Store) List(ctx context.Context, in entitylabel.ListInput) (Lists, error) {
	if _, err := ownerType(in.Owners); err != nil {
		return Lists{}, err
	}
	return pipeline.ReadNested(ctx, s.env, listRead{s: s, in: in})
}

// ownerType is the entity type of the owners. No owner has none, and an owner with no type or
// a list that mixes types is invalid input.
func ownerType(owners []entity.RuntimeID) (entity.Type, error) {
	var typ entity.Type
	for i, o := range owners {
		if o.Type == "" || (i > 0 && o.Type != typ) {
			return "", errcode.NewEntity(entity.EntityLabelKind{}.FieldType(), errcode.Search, errcode.InvalidInput).
				WithMsg("the owners must name one entity type")
		}
		typ = o.Type
	}
	return typ, nil
}

// listRead is the read of Store.List.
type listRead struct {
	s  *Store
	in entitylabel.ListInput
}

func (r listRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: entitylabel.ListOperation(r.typ())}
}

// typ is the entity type of the owners, which List checked.
func (r listRead) typ() entity.Type {
	typ, _ := ownerType(r.in.Owners)
	return typ
}

func (listRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r listRead) Parents() []entitylabel.Owner {
	out := make([]entitylabel.Owner, len(r.in.Owners))
	for i, id := range r.in.Owners {
		out[i] = entitylabel.OwnerOf(id)
	}
	return out
}

// Targets names no entity: a label is read with its owner, so no end needs a decision.
func (listRead) Targets(context.Context, pgx.Tx, []entitylabel.Owner) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r listRead) Read(ctx context.Context, tx pgx.Tx, owners []entitylabel.Owner, _ pipeline.Readable) ([]entitylabel.List, error) {
	return r.page(ctx, tx, owners)
}

// page reads one page of each owner with the connection conn.
func (r listRead) page(ctx context.Context, conn search.DB, owners []entitylabel.Owner) ([]entitylabel.List, error) {
	in := r.in
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, r.s.searcher, conn, search.Partition[entitylabel.Label, entitylabel.Owner]{
		Parents: owners,
		Column:  ownerColumn,
		Query: search.Query{
			Where:   search.And(search.Eq(schema.EntityLabelsEntityType, string(r.typ())), search.LabelFilter(in.Filter)),
			Order:   order,
			Page:    in.Page,
			Columns: labelColumns(),
			Skip:    in.Skip,
		},
		ParentKey: labelOwner{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]entitylabel.List, len(owners))
	for i, o := range owners {
		page, ok := pages[o]
		if !ok {
			page = query.Result[entitylabel.Label]{Items: []entitylabel.Label{}}
		}
		out[i] = entitylabel.List{Owner: o.Runtime(), Page: page}
	}
	return out, nil
}

// labelColumns are the columns labelScanner reads, in order.
func labelColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.EntityLabelsID, schema.EntityLabelsEntityType, ownerColumn, schema.EntityLabelsKey,
		schema.EntityLabelsValue, schema.EntityLabelsCreatedAt, schema.EntityLabelsUpdatedAt,
	}
}

// labelScanner reads a row of entity_labels.
type labelScanner struct{}

func (labelScanner) Scan(r search.Row) (entitylabel.Label, error) {
	var (
		l          entitylabel.Label
		id, entID  uuid.UUID
		entityType string
		created    time.Time
		updated    time.Time
	)
	if err := r.Scan(&id, &entityType, &entID, &l.Key, &l.Value, &created, &updated); err != nil {
		return entitylabel.Label{}, err
	}
	l.ID = entity.NewFieldID[entity.EntityLabelKind](id)
	l.Owner = entity.RuntimeID{Type: entity.Type(entityType), UUID: entID}
	l.CreatedAt, l.UpdatedAt = created, updated
	return l, nil
}

// labelOwner names the owner of a label of a partitioned search.
type labelOwner struct{}

func (labelOwner) ParentOf(l entitylabel.Label) entitylabel.Owner {
	return entitylabel.OwnerOf(l.Owner)
}
