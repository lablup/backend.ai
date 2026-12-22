package metricchartstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/metricchart/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func requestUser(ctx context.Context) (entity.UserID, bool) {
	u, ok := requestctx.ActingUser(ctx)
	return u.ID, ok
}

func noActor(op errcode.Operation) error {
	return errcode.NewEntity(metricchart.Type(), op, errcode.Unauthorized).WithMsg("no acting user")
}

// Create makes a chart of a user. The gate is the UPDATE of the user. The target is not read. A
// user that has Options.MaxPerUser charts gets InvalidInput, and one that is not ready a
// conflict.
func (s *Store) Create(ctx context.Context, in metricchart.CreateInput) (metricchart.Chart, error) {
	c, err := in.Chart(s.checker)
	if err != nil {
		return metricchart.Chart{}, err
	}
	return pipeline.Write(ctx, s.env, createWrite{s: s, chart: c})
}

// CreateMy makes a chart of the acting user; the UserID of in is not read.
func (s *Store) CreateMy(ctx context.Context, in metricchart.CreateInput) (metricchart.Chart, error) {
	u, ok := requestUser(ctx)
	if !ok {
		return metricchart.Chart{}, noActor(errcode.Create)
	}
	in.UserID = u
	return s.Create(ctx, in)
}

type createWrite struct {
	s     *Store
	chart metricchart.Chart
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: metricchart.CreateOperation(), ID: w.chart.UserID.Runtime()}
}

func (createWrite) AuditDetail() string { return "metric chart" }

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (metricchart.Chart, error) {
	c := w.chart
	if err := w.s.userReady(ctx, tx, c.UserID, errcode.Create); err != nil {
		return metricchart.Chart{}, err
	}
	n, err := w.s.q.CountMetricCharts(ctx, tx, c.UserID)
	if err != nil {
		return metricchart.Chart{}, db.TranslateError(err, metricchart.Type(), errcode.Create)
	}
	if n >= int64(w.s.maxPerUser) {
		return metricchart.Chart{}, metricchart.TooMany(w.s.maxPerUser)
	}
	got, err := w.s.q.CreateMetricChart(ctx, tx, sqlgen.CreateMetricChartParams{
		UserID: c.UserID, TargetType: string(c.TargetType), TargetID: nullUUID(c.TargetID), Source: string(c.Source),
		Name: c.Name, Query: c.Query, Unit: nullText(c.Unit), Rank: c.Rank,
	})
	if err != nil {
		return metricchart.Chart{}, db.TranslateError(err, metricchart.Type(), errcode.Create)
	}
	return chartOf(got), nil
}

// Update changes the fields of in. The changed chart is checked as a whole. The gate is the
// UPDATE of the user of the chart.
func (s *Store) Update(ctx context.Context, id metricchart.ID, in metricchart.UpdateInput) (metricchart.Chart, error) {
	if err := in.Validate(s.checker); err != nil {
		return metricchart.Chart{}, err
	}
	return pipeline.Write(ctx, s.env, updateWrite{s: s, id: id, in: in})
}

type updateWrite struct {
	s  *Store
	id metricchart.ID
	in metricchart.UpdateInput
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: metricchart.UpdateOperation()}
}

func (w updateWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerIn(ctx, tx, w.id, errcode.Update)
}

func (w updateWrite) AuditDetail() string { return "metric chart " + w.id.String() }

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (metricchart.Chart, error) {
	row, err := w.s.q.LockMetricChart(ctx, tx, w.id.UUID())
	if err != nil {
		return metricchart.Chart{}, db.TranslateError(err, metricchart.Type(), errcode.Update)
	}
	if err := w.s.userReady(ctx, tx, row.UserID, errcode.Update); err != nil {
		return metricchart.Chart{}, err
	}
	c, err := w.in.Apply(chartOf(row))
	if err != nil {
		return metricchart.Chart{}, err
	}
	got, err := w.s.q.UpdateMetricChart(ctx, tx, sqlgen.UpdateMetricChartParams{
		ID: w.id.UUID(), TargetType: string(c.TargetType), TargetID: nullUUID(c.TargetID), Source: string(c.Source),
		Name: c.Name, Query: c.Query, Unit: nullText(c.Unit), Rank: c.Rank,
	})
	if err != nil {
		return metricchart.Chart{}, db.TranslateError(err, metricchart.Type(), errcode.Update)
	}
	return chartOf(got), nil
}

// Purge deletes a chart and returns it as it was. The gate is the UPDATE of its user.
func (s *Store) Purge(ctx context.Context, id metricchart.ID) (metricchart.Chart, error) {
	return pipeline.Write(ctx, s.env, purgeWrite{s: s, id: id})
}

type purgeWrite struct {
	s  *Store
	id metricchart.ID
}

func (purgeWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: metricchart.PurgeOperation()}
}

func (w purgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerIn(ctx, tx, w.id, errcode.Purge)
}

// AuditDetail names the chart. A bulk purge has no detail: its entries name the users.
func (w purgeWrite) AuditDetail() string { return "metric chart " + w.id.String() }

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (metricchart.Chart, error) {
	return w.s.purge(ctx, tx, w.id)
}

// purge deletes the chart and returns it as it was, or NotFound.
func (s *Store) purge(ctx context.Context, tx pgx.Tx, id metricchart.ID) (metricchart.Chart, error) {
	row, err := s.q.LockMetricChart(ctx, tx, id.UUID())
	if err != nil {
		return metricchart.Chart{}, db.TranslateError(err, metricchart.Type(), errcode.Purge)
	}
	if err := s.userReady(ctx, tx, row.UserID, errcode.Purge); err != nil {
		return metricchart.Chart{}, err
	}
	n, err := s.q.PurgeMetricChart(ctx, tx, id.UUID())
	if err != nil {
		return metricchart.Chart{}, db.TranslateError(err, metricchart.Type(), errcode.Purge)
	}
	if n == 0 {
		return metricchart.Chart{}, errcode.NewEntity(metricchart.Type(), errcode.Purge, errcode.NotFound)
	}
	return chartOf(row), nil
}

// PartialBulkPurge deletes each chart of ids. A chart that fails is in Failed and does not undo
// the others. The gate is the UPDATE of the user of each chart.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []metricchart.ID) (query.Partial[metricchart.ID, metricchart.Chart], error) {
	if err := metricchart.ValidateBulkIDs(ids); err != nil {
		return query.Partial[metricchart.ID, metricchart.Chart]{}, err
	}
	return pipeline.WriteBulk(ctx, s.env, bulkPurgeWrite{s: s, ids: ids})
}

type bulkPurgeWrite struct {
	s   *Store
	ids []metricchart.ID
}

func (bulkPurgeWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: metricchart.BulkPurgeOperation(), Kind: rbac.BulkFieldOwners}
}

func (w bulkPurgeWrite) Items() []metricchart.ID { return w.ids }

// Targets is not called: the users are read by FieldOwners.
func (bulkPurgeWrite) Targets(metricchart.ID) []entity.RuntimeID { return nil }

func (w bulkPurgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx, ids []metricchart.ID) ([]entity.RuntimeID, error) {
	return w.s.ownersIn(ctx, tx, ids, errcode.Purge)
}

func (w bulkPurgeWrite) Write(ctx context.Context, tx pgx.Tx, id metricchart.ID) (metricchart.Chart, error) {
	return w.s.purge(ctx, tx, id)
}
