package metricpresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricpreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toMetricPreset(r sqlgen.GetMetricPresetRow) metricpreset.MetricPreset {
	v := metricpreset.MetricPreset{
		ID:            r.ID,
		Name:          r.Name,
		Rank:          r.Rank,
		CategoryID:    r.CategoryID,
		MetricName:    r.MetricName,
		QueryTemplate: r.QueryTemplate,
		FilterLabels:  r.FilterLabels,
		GroupLabels:   r.GroupLabels,
		CreatedAt:     r.CreatedAt.Time,
		UpdatedAt:     r.UpdatedAt.Time,
	}
	if v.FilterLabels == nil {
		v.FilterLabels = []string{}
	}
	if v.GroupLabels == nil {
		v.GroupLabels = []string{}
	}
	if r.Description.Valid {
		v.Description = &r.Description.String
	}
	if r.TargetType.Valid {
		t := metricpreset.TargetType(r.TargetType.String)
		v.TargetType = &t
	}
	if r.TimeWindow.Valid {
		v.TimeWindow = &r.TimeWindow.String
	}
	return v
}

// nonNil returns an empty list for nil: the columns are NOT NULL.
func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

// createSpec is the row.EntityCreator of a metric preset: the row and the node created
// in the public scope. A non-nil id is the id of the row (a seed), else the table makes one.
type createSpec struct {
	q      *sqlgen.Queries
	in     metricpreset.CreateInput
	id     *entity.MetricPresetID
	public entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (metricpreset.MetricPreset, error) {
	p := sqlgen.CreateMetricPresetParams{
		Name:          c.in.Name,
		Description:   text(c.in.Description),
		CategoryID:    c.in.CategoryID,
		MetricName:    c.in.MetricName,
		QueryTemplate: c.in.QueryTemplate,
		TimeWindow:    text(c.in.TimeWindow),
		FilterLabels:  nonNil(c.in.FilterLabels),
		GroupLabels:   nonNil(c.in.GroupLabels),
	}
	if c.in.Rank != nil {
		p.Rank = int32(*c.in.Rank)
	}
	if c.in.TargetType != nil {
		p.TargetType = pgtype.Text{String: string(*c.in.TargetType), Valid: true}
	}
	var created sqlgen.CreateMetricPresetRow
	var err error
	if c.id == nil {
		created, err = c.q.CreateMetricPreset(ctx, tx, p)
	} else {
		var r sqlgen.CreateMetricPresetWithIDRow
		r, err = c.q.CreateMetricPresetWithID(ctx, tx, sqlgen.CreateMetricPresetWithIDParams{
			ID: *c.id, Name: p.Name, Description: p.Description, Rank: p.Rank, CategoryID: p.CategoryID,
			TargetType: p.TargetType, MetricName: p.MetricName, QueryTemplate: p.QueryTemplate,
			TimeWindow: p.TimeWindow, FilterLabels: p.FilterLabels, GroupLabels: p.GroupLabels,
		})
		created = sqlgen.CreateMetricPresetRow(r)
	}
	if err != nil {
		return metricpreset.MetricPreset{}, db.TranslateError(err, metricpreset.Type(), errcode.Create)
	}
	return toMetricPreset(sqlgen.GetMetricPresetRow(created)), nil
}

func (createSpec) Target(v metricpreset.MetricPreset) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(metricpreset.MetricPreset) []entity.RuntimeID {
	return []entity.RuntimeID{c.public}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.MetricPresetID
	in metricpreset.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[metricpreset.MetricPreset], error) {
	in := u.in
	cur, found, err := db.Optional(u.q.LockMetricPreset(ctx, tx, u.id))
	if err != nil {
		return row.Updated[metricpreset.MetricPreset]{}, db.TranslateError(err, metricpreset.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[metricpreset.MetricPreset]{}, nil
	}
	if err := u.checkLabels(cur); err != nil {
		return row.Updated[metricpreset.MetricPreset]{}, err
	}
	p := sqlgen.UpdateMetricPresetParams{ID: u.id}
	if v, ok := in.Name.Get(); ok {
		p.Name = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := in.Description.Get(); ok {
		p.Description = pgtype.Text{String: v, Valid: true}
	}
	p.ClearDescription = in.Description.IsNull()
	if v, ok := in.Rank.Get(); ok {
		p.Rank = pgtype.Int4{Int32: int32(v), Valid: true}
	}
	if v, ok := in.CategoryID.Get(); ok {
		p.CategoryID = uuid.NullUUID{UUID: v.UUID(), Valid: true}
	}
	p.ClearCategory = in.CategoryID.IsNull()
	if v, ok := in.TargetType.Get(); ok {
		if err := u.checkTargetType(ctx, tx, cur, v); err != nil {
			return row.Updated[metricpreset.MetricPreset]{}, err
		}
		p.TargetType = pgtype.Text{String: string(v), Valid: true}
	}
	if v, ok := in.MetricName.Get(); ok {
		p.MetricName = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := in.QueryTemplate.Get(); ok {
		p.QueryTemplate = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := in.TimeWindow.Get(); ok {
		p.TimeWindow = pgtype.Text{String: v, Valid: true}
	}
	p.ClearTimeWindow = in.TimeWindow.IsNull()
	if v, ok := in.FilterLabels.Get(); ok {
		p.FilterLabels = nonNil(v)
	}
	if v, ok := in.GroupLabels.Get(); ok {
		p.GroupLabels = nonNil(v)
	}
	r, found, err := db.Optional(u.q.UpdateMetricPreset(ctx, tx, p))
	if err != nil {
		return row.Updated[metricpreset.MetricPreset]{}, db.TranslateError(err, metricpreset.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[metricpreset.MetricPreset]{}, nil
	}
	return row.Updated[metricpreset.MetricPreset]{Value: toMetricPreset(sqlgen.GetMetricPresetRow(r)), Change: row.Changed}, nil
}

// checkLabels checks the labels the preset ends up with against the target type it ends up with.
func (u updateSpec) checkLabels(cur sqlgen.LockMetricPresetRow) error {
	in := u.in
	if in.TargetType.IsOmitted() && in.FilterLabels.IsOmitted() && in.GroupLabels.IsOmitted() {
		return nil
	}
	var target *metricpreset.TargetType
	if cur.TargetType.Valid {
		t := metricpreset.TargetType(cur.TargetType.String)
		target = &t
	}
	if v, ok := in.TargetType.Get(); ok {
		target = &v
	}
	filter, group := cur.FilterLabels, cur.GroupLabels
	if v, ok := in.FilterLabels.Get(); ok {
		filter = v
	}
	if v, ok := in.GroupLabels.Get(); ok {
		group = v
	}
	return metricpreset.CheckLabels(errcode.Update, target, filter, group)
}

// checkTargetType refuses a change of the target type while an auto scaling rule or an idle
// checker uses the preset. A value the row already holds is not a change.
func (u updateSpec) checkTargetType(ctx context.Context, tx pgx.Tx, cur sqlgen.LockMetricPresetRow, t metricpreset.TargetType) error {
	if cur.TargetType.Valid && cur.TargetType.String == string(t) {
		return nil
	}
	byRule, err := u.q.MetricPresetUsedByScalingRule(ctx, tx, u.id)
	if err != nil {
		return db.TranslateError(err, metricpreset.Type(), errcode.Update)
	}
	byChecker, err := u.q.MetricPresetUsedByIdleChecker(ctx, tx, &u.id)
	if err != nil {
		return db.TranslateError(err, metricpreset.Type(), errcode.Update)
	}
	if byRule || byChecker {
		return errcode.NewEntity(metricpreset.Type(), errcode.Update, errcode.Conflict).
			WithMsg("the target type cannot change while an auto scaling rule or an idle checker uses the preset")
	}
	return nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a metric preset. The RESTRICT foreign keys of the auto scaling
// rules and the idle checkers refuse a preset that is in use: db.TranslateError maps it to a conflict.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.MetricPresetID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeMetricPreset(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, metricpreset.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
