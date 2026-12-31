package runtimevariantstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/runtimevariant/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// VariantStore runs the operations of the runtime variant entity. Build it with New.
type VariantStore struct {
	std      standard.Env
	rows     variantRows
	graph    *graph.Writer
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[runtimevariant.Variant]
	orders   search.OrderMap[runtimevariant.VariantOrderField]
}

// New returns the VariantStore. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*VariantStore, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.RuntimeVariants,
		Entity:    runtimevariant.VariantType(),
		ID:        schema.RuntimeVariantsID,
		CreatedAt: schema.RuntimeVariantsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &VariantStore{
		std:      d.standardEnv(),
		graph:    d.Graph,
		public:   d.Pipeline.Gate.PublicID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, variantScanner{}),
		orders: search.OrderMap[runtimevariant.VariantOrderField]{
			runtimevariant.VariantOrderCreatedAt: search.Col(schema.RuntimeVariantsCreatedAt),
			runtimevariant.VariantOrderUpdatedAt: search.Col(schema.RuntimeVariantsUpdatedAt),
			runtimevariant.VariantOrderName:      search.Col(schema.RuntimeVariantsName),
		},
	}
	s.rows = variantRows{s: s}
	return s, nil
}

// Create makes a runtime variant with its permission graph node in the public scope. The gate
// is the global CREATE. A taken name is a conflict.
func (s *VariantStore) Create(ctx context.Context, in runtimevariant.VariantCreateInput) (runtimevariant.Variant, error) {
	return pipeline.Write(ctx, s.std.Pipeline, variantCreateWrite{s: s, in: in})
}

// variantCreateWrite is the write of Create. The audit entry names the row it made.
type variantCreateWrite struct {
	s  *VariantStore
	in runtimevariant.VariantCreateInput
}

func (variantCreateWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: runtimevariant.VariantCreateOperation()}
}

func (w variantCreateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (runtimevariant.Variant, error) {
	if err := w.in.Validate(); err != nil {
		return runtimevariant.Variant{}, err
	}
	return row.Create(ctx, w.s.graph, tx, variantCreateSpec{q: w.s.q, in: w.in, public: w.s.public})
}

func (variantCreateWrite) AuditTargets(v runtimevariant.Variant) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a runtime variant, read from the primary. A read records no audit entry.
func (s *VariantStore) Get(ctx context.Context, id entity.RuntimeVariantID) (runtimevariant.Variant, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each runtime variant of ids. One the acting user cannot read or that does not
// exist is in Failed.
func (s *VariantStore) BulkGet(ctx context.Context, ids []entity.RuntimeVariantID) (query.Partial[entity.RuntimeVariantID, runtimevariant.Variant], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays and a null description is cleared. A
// taken name is a conflict.
func (s *VariantStore) Update(ctx context.Context, id entity.RuntimeVariantID, in runtimevariant.VariantUpdateInput) (runtimevariant.Variant, error) {
	return standard.Update(ctx, s.std, s.rows, runtimevariant.VariantUpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each runtime variant of items. An item that fails is in Failed and
// does not undo the others.
func (s *VariantStore) PartialBulkUpdate(ctx context.Context, items []runtimevariant.VariantUpdateItem) (query.Partial[entity.RuntimeVariantID, runtimevariant.Variant], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row, its presets and its deployment revision presets, with their graph
// nodes, in the request, and returns the row as it was. A runtime variant that a deployment
// revision uses is a conflict.
func (s *VariantStore) Purge(ctx context.Context, id entity.RuntimeVariantID) (runtimevariant.Variant, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *VariantStore) PartialBulkPurge(ctx context.Context, ids []entity.RuntimeVariantID) (query.Partial[entity.RuntimeVariantID, runtimevariant.Variant], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// variantRows is the runtime variant table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate and standard.Searchable.
type variantRows struct {
	s *VariantStore
}

func (variantRows) Type() entity.Type { return runtimevariant.VariantType() }

func (variantRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               runtimevariant.VariantGetOperation(),
		Update:            runtimevariant.VariantUpdateOperation(),
		Purge:             runtimevariant.VariantPurgeOperation(),
		BulkGet:           runtimevariant.VariantBulkGetOperation(),
		PartialBulkUpdate: runtimevariant.VariantPartialBulkUpdateOperation(),
		PartialBulkPurge:  runtimevariant.VariantPartialBulkPurgeOperation(),
	}
}

func (variantRows) ValidateIDs(op errcode.Operation, ids []entity.RuntimeVariantID) error {
	return runtimevariant.ValidateVariantBulkIDs(op, ids)
}

func (r variantRows) Read(ctx context.Context, tx pgx.Tx, id entity.RuntimeVariantID, op errcode.Operation) (runtimevariant.Variant, error) {
	got, err := r.s.q.GetRuntimeVariant(ctx, tx, id)
	if err != nil {
		return runtimevariant.Variant{}, db.TranslateError(err, runtimevariant.VariantType(), op)
	}
	return toVariant(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r variantRows) Lock(ctx context.Context, tx pgx.Tx, id entity.RuntimeVariantID, op errcode.Operation) (runtimevariant.Variant, error) {
	got, err := r.s.q.LockRuntimeVariant(ctx, tx, id)
	if err != nil {
		return runtimevariant.Variant{}, db.TranslateError(err, runtimevariant.VariantType(), op)
	}
	return toVariant(got), nil
}

func (r variantRows) PurgeRow(id entity.RuntimeVariantID) row.Purger {
	return variantPurger{s: r.s, id: id}
}

func (variantRows) Updatable(runtimevariant.Variant) error { return nil }

func (r variantRows) UpdateRow(id entity.RuntimeVariantID, in runtimevariant.VariantUpdateInput) row.Updater[runtimevariant.Variant] {
	return variantUpdater{q: r.s.q, id: id, in: in}
}

func (variantRows) SearchOp() rbac.GlobalOp { return runtimevariant.VariantSearchOperation() }

func (r variantRows) Searcher() *search.Searcher[runtimevariant.Variant] { return r.s.searcher }

func (r variantRows) SearchQuery(in runtimevariant.VariantSearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func toVariant(r sqlgen.RuntimeVariant) runtimevariant.Variant {
	return runtimevariant.Variant{
		ID:                      r.ID,
		Name:                    r.Name,
		Description:             textPtr(r.Description),
		ReadsVfolderConfigFiles: r.ReadsVfolderConfigFiles,
		DefaultModelDefinition:  r.DefaultModelDefinition,
		MetricsEndpoint:         metricsEndpointOf(int4Ptr(r.MetricsPort), textPtr(r.MetricsPath)),
		CreatedAt:               r.CreatedAt.Time,
		UpdatedAt:               r.UpdatedAt.Time,
	}
}

// metricsEndpointOf is the endpoint of the two columns, which are both NULL or neither.
func metricsEndpointOf(port *int32, path *string) *metricsendpoint.Endpoint {
	if port == nil || path == nil {
		return nil
	}
	return &metricsendpoint.Endpoint{Port: *port, Path: *path}
}

func int4Ptr(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

// variantCreateSpec is the row.EntityCreator of a runtime variant: the row and the node created
// in the public scope.
type variantCreateSpec struct {
	q      *sqlgen.Queries
	in     runtimevariant.VariantCreateInput
	public entity.RuntimeID
}

func (c variantCreateSpec) Insert(ctx context.Context, tx pgx.Tx) (runtimevariant.Variant, error) {
	p := sqlgen.CreateRuntimeVariantParams{Name: c.in.Name, Description: text(c.in.Description)}
	if m := c.in.MetricsEndpoint; m != nil {
		p.MetricsPort, p.MetricsPath = pgtype.Int4{Int32: m.Port, Valid: true}, pgtype.Text{String: m.Path, Valid: true}
	}
	created, err := c.q.CreateRuntimeVariant(ctx, tx, p)
	if err != nil {
		return runtimevariant.Variant{}, db.TranslateError(err, runtimevariant.VariantType(), errcode.Create)
	}
	return toVariant(created), nil
}

func (variantCreateSpec) Target(v runtimevariant.Variant) entity.RuntimeID { return v.ID.Runtime() }

func (c variantCreateSpec) CreatedIn(runtimevariant.Variant) []entity.RuntimeID {
	return []entity.RuntimeID{c.public}
}

func (variantCreateSpec) Preconditions() []row.Precondition { return nil }

// variantUpdater is the row.Updater of the fields a user edits.
type variantUpdater struct {
	q  *sqlgen.Queries
	id entity.RuntimeVariantID
	in runtimevariant.VariantUpdateInput
}

func (u variantUpdater) Update(ctx context.Context, tx pgx.Tx) (row.Updated[runtimevariant.Variant], error) {
	p := sqlgen.UpdateRuntimeVariantParams{ID: u.id}
	if name, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: name, Valid: true}
	}
	if desc, ok := u.in.Description.Get(); ok {
		p.Description = pgtype.Text{String: desc, Valid: true}
	}
	p.ClearDescription = u.in.Description.IsNull()
	if m, ok := u.in.MetricsEndpoint.Get(); ok {
		p.MetricsPort, p.MetricsPath = pgtype.Int4{Int32: m.Port, Valid: true}, pgtype.Text{String: m.Path, Valid: true}
	}
	p.ClearMetricsEndpoint = u.in.MetricsEndpoint.IsNull()
	r, found, err := db.Optional(u.q.UpdateRuntimeVariant(ctx, tx, p))
	if err != nil {
		return row.Updated[runtimevariant.Variant]{}, db.TranslateError(err, runtimevariant.VariantType(), errcode.Update)
	}
	if !found {
		return row.Updated[runtimevariant.Variant]{}, nil
	}
	return row.Updated[runtimevariant.Variant]{Value: toVariant(r), Change: row.Changed}, nil
}

func (variantUpdater) Guards() []row.Guard { return nil }

// variantPurger is the row.Purger of a runtime variant. It deletes the presets and the
// deployment revision presets of the runtime variant first, with their graph nodes: the
// foreign keys delete the rows with the runtime variant, not the nodes.
type variantPurger struct {
	s  *VariantStore
	id entity.RuntimeVariantID
}

func (p variantPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	presets, err := p.s.q.DeleteRuntimeVariantPresetsOfVariant(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, runtimevariant.VariantType(), errcode.Purge)
	}
	for _, id := range presets {
		if err := p.s.graph.Teardown(ctx, tx, id.Runtime()); err != nil {
			return false, err
		}
	}
	deployed, err := p.s.q.DeleteDeploymentPresetsOfVariant(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, runtimevariant.VariantType(), errcode.Purge)
	}
	for _, id := range deployed {
		if err := p.s.graph.Teardown(ctx, tx, id.Runtime()); err != nil {
			return false, err
		}
	}
	n, err := p.s.q.PurgeRuntimeVariant(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, runtimevariant.VariantType(), errcode.Purge)
	}
	return n > 0, nil
}

func (p variantPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (variantPurger) Guards() []row.Guard { return nil }

func (p variantPurger) Conflicts() []row.Conflict {
	return []row.Conflict{revisionUses{q: p.s.q, id: p.id}}
}

// revisionUses is the conflict of a purge of a runtime variant that a deployment revision
// runs on.
type revisionUses struct {
	q  *sqlgen.Queries
	id entity.RuntimeVariantID
}

func (c revisionUses) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.RuntimeVariantUsedByRevision(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, runtimevariant.VariantType(), errcode.Purge)
	}
	return used, nil
}

func (revisionUses) Err() error {
	return errcode.NewEntity(runtimevariant.VariantType(), errcode.Purge, errcode.Conflict).
		WithMsg("a deployment revision uses the runtime variant")
}
