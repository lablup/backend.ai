package runtimevariantstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// PresetStore runs the operations of the runtime variant preset entity. Build it with
// NewPreset.
type PresetStore struct {
	std      standard.Env
	rows     presetRows
	graph    *graph.Writer
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[runtimevariant.Preset]
	orders   search.OrderMap[runtimevariant.PresetOrderField]
}

// NewPreset returns the PresetStore. It builds the sqlc queries and the searcher of the table.
func NewPreset(d Deps) (*PresetStore, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.RuntimeVariantPresets,
		Entity:    runtimevariant.PresetType(),
		ID:        schema.RuntimeVariantPresetsID,
		CreatedAt: schema.RuntimeVariantPresetsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &PresetStore{
		std:      d.standardEnv(),
		graph:    d.Graph,
		public:   d.Gate.PublicID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, presetScanner{}),
		orders: search.OrderMap[runtimevariant.PresetOrderField]{
			runtimevariant.PresetOrderCreatedAt:         search.Col(schema.RuntimeVariantPresetsCreatedAt),
			runtimevariant.PresetOrderUpdatedAt:         search.Col(schema.RuntimeVariantPresetsUpdatedAt),
			runtimevariant.PresetOrderName:              search.Col(schema.RuntimeVariantPresetsName),
			runtimevariant.PresetOrderRank:              search.Col(schema.RuntimeVariantPresetsRank),
			runtimevariant.PresetOrderAddedVersion:      search.NullableCol(schema.RuntimeVariantPresetsAddedVersion),
			runtimevariant.PresetOrderDeprecatedVersion: search.NullableCol(schema.RuntimeVariantPresetsDeprecatedVersion),
		},
	}
	s.rows = presetRows{s: s}
	return s, nil
}

// Create makes a runtime variant preset with its permission graph node in the public scope.
// The gate is the global CREATE. The rank is the largest rank of the runtime variant plus 100.
// A name taken in the runtime variant is a conflict, and a runtime variant that does not exist
// is invalid input.
func (s *PresetStore) Create(ctx context.Context, in runtimevariant.PresetCreateInput) (runtimevariant.Preset, error) {
	return pipeline.Write(ctx, s.std.Pipeline, presetCreateWrite{s: s, in: in})
}

// presetCreateWrite is the write of Create. The audit entry names the row it made.
type presetCreateWrite struct {
	s  *PresetStore
	in runtimevariant.PresetCreateInput
}

func (presetCreateWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: runtimevariant.PresetCreateOperation()}
}

func (w presetCreateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (runtimevariant.Preset, error) {
	if err := w.in.Validate(); err != nil {
		return runtimevariant.Preset{}, err
	}
	return row.Create(ctx, w.s.graph, tx, presetCreateSpec{q: w.s.q, in: w.in, public: w.s.public})
}

func (presetCreateWrite) AuditTargets(v runtimevariant.Preset) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a runtime variant preset, read from the primary. A read records no audit entry.
func (s *PresetStore) Get(ctx context.Context, id entity.RuntimeVariantPresetID) (runtimevariant.Preset, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each runtime variant preset of ids. One the acting user cannot read or that
// does not exist is in Failed.
func (s *PresetStore) BulkGet(ctx context.Context, ids []entity.RuntimeVariantPresetID) (query.Partial[entity.RuntimeVariantPresetID, runtimevariant.Preset], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent. The fields that depend on each other are checked on the row
// the update ends with: a flag is for the target args only, and a default value is a value of
// the value type. A name taken in the runtime variant is a conflict.
func (s *PresetStore) Update(ctx context.Context, id entity.RuntimeVariantPresetID, in runtimevariant.PresetUpdateInput) (runtimevariant.Preset, error) {
	return standard.Update(ctx, s.std, s.rows, runtimevariant.PresetUpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each runtime variant preset of items. An item that fails is in
// Failed and does not undo the others.
func (s *PresetStore) PartialBulkUpdate(ctx context.Context, items []runtimevariant.PresetUpdateItem) (query.Partial[entity.RuntimeVariantPresetID, runtimevariant.Preset], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. The
// values of the deployment revision presets that name the preset go with it, and the values of
// the revisions stay with no preset.
func (s *PresetStore) Purge(ctx context.Context, id entity.RuntimeVariantPresetID) (runtimevariant.Preset, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *PresetStore) PartialBulkPurge(ctx context.Context, ids []entity.RuntimeVariantPresetID) (query.Partial[entity.RuntimeVariantPresetID, runtimevariant.Preset], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// presetRows is the runtime variant preset table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Immediate and standard.Searchable.
type presetRows struct {
	s *PresetStore
}

func (presetRows) Type() entity.Type { return runtimevariant.PresetType() }

func (presetRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               runtimevariant.PresetGetOperation(),
		Update:            runtimevariant.PresetUpdateOperation(),
		Purge:             runtimevariant.PresetPurgeOperation(),
		BulkGet:           runtimevariant.PresetBulkGetOperation(),
		PartialBulkUpdate: runtimevariant.PresetPartialBulkUpdateOperation(),
		PartialBulkPurge:  runtimevariant.PresetPartialBulkPurgeOperation(),
	}
}

func (presetRows) ValidateIDs(op errcode.Operation, ids []entity.RuntimeVariantPresetID) error {
	return runtimevariant.ValidatePresetBulkIDs(op, ids)
}

func (r presetRows) Read(ctx context.Context, tx pgx.Tx, id entity.RuntimeVariantPresetID, op errcode.Operation) (runtimevariant.Preset, error) {
	got, err := r.s.q.GetRuntimeVariantPreset(ctx, tx, id)
	if err != nil {
		return runtimevariant.Preset{}, db.TranslateError(err, runtimevariant.PresetType(), op)
	}
	return toPreset(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r presetRows) Lock(ctx context.Context, tx pgx.Tx, id entity.RuntimeVariantPresetID, op errcode.Operation) (runtimevariant.Preset, error) {
	got, err := r.s.q.LockRuntimeVariantPreset(ctx, tx, id)
	if err != nil {
		return runtimevariant.Preset{}, db.TranslateError(err, runtimevariant.PresetType(), op)
	}
	return toPreset(sqlgen.GetRuntimeVariantPresetRow(got)), nil
}

func (r presetRows) PurgeRow(id entity.RuntimeVariantPresetID) row.Purger {
	return presetPurger{q: r.s.q, id: id}
}

func (presetRows) Updatable(runtimevariant.Preset) error { return nil }

func (r presetRows) UpdateRow(id entity.RuntimeVariantPresetID, in runtimevariant.PresetUpdateInput) row.Updater[runtimevariant.Preset] {
	return presetUpdater{q: r.s.q, id: id, in: in}
}

func (presetRows) SearchOp() rbac.GlobalOp { return runtimevariant.PresetSearchOperation() }

func (r presetRows) Searcher() *search.Searcher[runtimevariant.Preset] { return r.s.searcher }

func (r presetRows) SearchQuery(in runtimevariant.PresetSearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func toPreset(r sqlgen.GetRuntimeVariantPresetRow) runtimevariant.Preset {
	return runtimevariant.Preset{
		ID:                r.ID,
		RuntimeVariantID:  r.RuntimeVariantID,
		Name:              r.Name,
		Description:       textPtr(r.Description),
		Rank:              r.Rank,
		Target:            runtimevariant.PresetTarget(r.PresetTarget),
		ValueType:         runtimevariant.PresetValueType(r.ValueType),
		DefaultValue:      textPtr(r.DefaultValue),
		Key:               r.Key,
		Required:          r.Required,
		AddedVersion:      textPtr(r.AddedVersion),
		DeprecatedVersion: textPtr(r.DeprecatedVersion),
		Category:          textPtr(r.Category),
		DisplayName:       textPtr(r.DisplayName),
		UIOption:          r.UiOption,
		CreatedAt:         r.CreatedAt.Time,
		UpdatedAt:         r.UpdatedAt.Time,
	}
}

// presetCreateSpec is the row.EntityCreator of a runtime variant preset: the row and the node
// created in the public scope.
type presetCreateSpec struct {
	q      *sqlgen.Queries
	in     runtimevariant.PresetCreateInput
	public entity.RuntimeID
}

func (c presetCreateSpec) Insert(ctx context.Context, tx pgx.Tx) (runtimevariant.Preset, error) {
	in := c.in
	created, err := c.q.CreateRuntimeVariantPreset(ctx, tx, sqlgen.CreateRuntimeVariantPresetParams{
		RuntimeVariantID:  in.RuntimeVariantID,
		Name:              in.Name,
		Description:       text(in.Description),
		RankStep:          runtimevariant.RankStep,
		PresetTarget:      string(in.Target),
		ValueType:         string(in.ValueType),
		DefaultValue:      text(in.DefaultValue),
		Key:               in.Key,
		Required:          in.Required,
		AddedVersion:      text(in.AddedVersion),
		DeprecatedVersion: text(in.DeprecatedVersion),
		Category:          text(in.Category),
		DisplayName:       text(in.DisplayName),
		UiOption:          in.UIOption,
	})
	if err != nil {
		return runtimevariant.Preset{}, db.TranslateError(err, runtimevariant.PresetType(), errcode.Create)
	}
	return toPreset(sqlgen.GetRuntimeVariantPresetRow(created)), nil
}

func (presetCreateSpec) Target(v runtimevariant.Preset) entity.RuntimeID { return v.ID.Runtime() }

func (c presetCreateSpec) CreatedIn(runtimevariant.Preset) []entity.RuntimeID {
	return []entity.RuntimeID{c.public}
}

func (presetCreateSpec) Preconditions() []row.Precondition { return nil }

// presetUpdater is the row.Updater of the fields a user edits.
type presetUpdater struct {
	q  *sqlgen.Queries
	id entity.RuntimeVariantPresetID
	in runtimevariant.PresetUpdateInput
}

func (u presetUpdater) Update(ctx context.Context, tx pgx.Tx) (row.Updated[runtimevariant.Preset], error) {
	cur, found, err := db.Optional(u.q.LockRuntimeVariantPreset(ctx, tx, u.id))
	if err != nil {
		return row.Updated[runtimevariant.Preset]{}, db.TranslateError(err, runtimevariant.PresetType(), errcode.Update)
	}
	if !found {
		return row.Updated[runtimevariant.Preset]{}, nil
	}
	if err := u.checkCombination(cur); err != nil {
		return row.Updated[runtimevariant.Preset]{}, err
	}
	r, found, err := db.Optional(u.q.UpdateRuntimeVariantPreset(ctx, tx, u.params()))
	if err != nil {
		return row.Updated[runtimevariant.Preset]{}, db.TranslateError(err, runtimevariant.PresetType(), errcode.Update)
	}
	if !found {
		return row.Updated[runtimevariant.Preset]{}, nil
	}
	return row.Updated[runtimevariant.Preset]{Value: toPreset(sqlgen.GetRuntimeVariantPresetRow(r)), Change: row.Changed}, nil
}

// checkCombination checks the target, the value type and the default value the preset ends up
// with. It runs when the input sets one of them: an update of another field does not stop at a
// row that was stored before the rule.
func (u presetUpdater) checkCombination(cur sqlgen.LockRuntimeVariantPresetRow) error {
	in := u.in
	if in.Target.IsOmitted() && in.ValueType.IsOmitted() && in.DefaultValue.IsOmitted() {
		return nil
	}
	target, valueType, defaultValue := runtimevariant.PresetTarget(cur.PresetTarget), runtimevariant.PresetValueType(cur.ValueType), textPtr(cur.DefaultValue)
	if v, ok := in.Target.Get(); ok {
		target = v
	}
	if v, ok := in.ValueType.Get(); ok {
		valueType = v
	}
	if v, ok := in.DefaultValue.Get(); ok {
		defaultValue = &v
	}
	if in.DefaultValue.IsNull() {
		defaultValue = nil
	}
	return runtimevariant.CheckCombination(errcode.Update, target, valueType, defaultValue)
}

// params turns the input into the arguments of the statement: a field left out is NULL, which
// the statement keeps, and a field sent as null is cleared by its flag.
func (u presetUpdater) params() sqlgen.UpdateRuntimeVariantPresetParams {
	in := u.in
	p := sqlgen.UpdateRuntimeVariantPresetParams{ID: u.id}
	set := func(dst *pgtype.Text, v string, ok bool) {
		if ok {
			*dst = pgtype.Text{String: v, Valid: true}
		}
	}
	v, ok := in.Name.Get()
	set(&p.Name, v, ok)
	if rank, ok := in.Rank.Get(); ok {
		p.Rank = pgtype.Int4{Int32: int32(rank), Valid: true}
	}
	v, ok = in.Description.Get()
	set(&p.Description, v, ok)
	p.ClearDescription = in.Description.IsNull()
	v, ok = in.Category.Get()
	set(&p.Category, v, ok)
	p.ClearCategory = in.Category.IsNull()
	v, ok = in.DisplayName.Get()
	set(&p.DisplayName, v, ok)
	p.ClearDisplayName = in.DisplayName.IsNull()
	if t, ok := in.Target.Get(); ok {
		set(&p.PresetTarget, string(t), true)
	}
	if t, ok := in.ValueType.Get(); ok {
		set(&p.ValueType, string(t), true)
	}
	v, ok = in.DefaultValue.Get()
	set(&p.DefaultValue, v, ok)
	p.ClearDefaultValue = in.DefaultValue.IsNull()
	v, ok = in.Key.Get()
	set(&p.Key, v, ok)
	if required, ok := in.Required.Get(); ok {
		p.Required = pgtype.Bool{Bool: required, Valid: true}
	}
	v, ok = in.AddedVersion.Get()
	set(&p.AddedVersion, v, ok)
	p.ClearAddedVersion = in.AddedVersion.IsNull()
	v, ok = in.DeprecatedVersion.Get()
	set(&p.DeprecatedVersion, v, ok)
	p.ClearDeprecatedVersion = in.DeprecatedVersion.IsNull()
	if raw, ok := in.UIOption.Get(); ok {
		p.UiOption = raw
	}
	p.ClearUiOption = in.UIOption.IsNull()
	return p
}

func (presetUpdater) Guards() []row.Guard { return nil }

// presetPurger is the row.Purger of a runtime variant preset. The foreign keys delete the
// values of the deployment revision presets that name it and leave the values of the revisions
// with no preset.
type presetPurger struct {
	q  *sqlgen.Queries
	id entity.RuntimeVariantPresetID
}

func (p presetPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeRuntimeVariantPreset(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, runtimevariant.PresetType(), errcode.Purge)
	}
	return n > 0, nil
}

func (p presetPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (presetPurger) Guards() []row.Guard { return nil }

func (presetPurger) Conflicts() []row.Conflict { return nil }
