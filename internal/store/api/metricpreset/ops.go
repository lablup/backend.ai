package metricpresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricpreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Create makes a metric preset. The gate is the global CREATE, so a superadmin only. The name is
// not unique.
func (s *Store) Create(ctx context.Context, in metricpreset.CreateInput) (metricpreset.MetricPreset, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in metricpreset.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: metricpreset.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (metricpreset.MetricPreset, error) {
	if err := w.in.Validate(); err != nil {
		return metricpreset.MetricPreset{}, err
	}
	if err := w.s.checkQuery(errcode.Create, w.in.QueryTemplate); err != nil {
		return metricpreset.MetricPreset{}, err
	}
	return createSpec{q: w.s.q, in: w.in}.Insert(ctx, tx)
}

func (createWrite) AuditTargets(v metricpreset.MetricPreset) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// checkQuery refuses a query template that is not PromQL.
func (s *Store) checkQuery(op errcode.Operation, expr string) error {
	if err := s.queries.CheckQuery(expr); err != nil {
		return errcode.NewEntity(metricpreset.Type(), op, errcode.InvalidInput).
			WithMsg("the query template is not valid PromQL: " + err.Error())
	}
	return nil
}

// Get returns a metric preset, read from the primary. Every signed-in user reads it, and a read
// records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.MetricPresetID) (metricpreset.MetricPreset, error) {
	return pipeline.ReadSignedIn(ctx, s.std.Pipeline, getRead{s: s, id: id})
}

// getRead is the read of Get.
type getRead struct {
	s  *Store
	id entity.MetricPresetID
}

func (getRead) Operation() rbac.Operation { return metricpreset.GetOperation() }

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx) (metricpreset.MetricPreset, error) {
	return r.s.rows.Read(ctx, tx, r.id, errcode.Read)
}

// BulkGet reads each metric preset of ids, for every signed-in user. One that does not exist is
// in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.MetricPresetID) (query.Partial[entity.MetricPresetID, metricpreset.MetricPreset], error) {
	if err := metricpreset.ValidateBulkIDs(errcode.Read, ids); err != nil {
		return query.Partial[entity.MetricPresetID, metricpreset.MetricPreset]{}, err
	}
	return pipeline.ReadSignedIn(ctx, s.std.Pipeline, bulkGetRead{s: s, ids: ids})
}

// bulkGetRead is the read of BulkGet.
type bulkGetRead struct {
	s   *Store
	ids []entity.MetricPresetID
}

func (bulkGetRead) Operation() rbac.Operation { return metricpreset.BulkGetOperation() }

func (bulkGetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRead) Read(ctx context.Context, tx pgx.Tx) (query.Partial[entity.MetricPresetID, metricpreset.MetricPreset], error) {
	var out query.Partial[entity.MetricPresetID, metricpreset.MetricPreset]
	raw := make([]uuid.UUID, len(r.ids))
	for i, id := range r.ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListMetricPresetsByIDs(ctx, tx, raw)
	if err != nil {
		return out, db.TranslateError(err, metricpreset.Type(), errcode.Read)
	}
	found := make(map[entity.MetricPresetID]metricpreset.MetricPreset, len(rows))
	for _, row := range rows {
		found[row.ID] = toMetricPreset(sqlgen.GetMetricPresetRow(row))
	}
	for _, id := range r.ids {
		if v, ok := found[id]; ok {
			out.Successes = append(out.Successes, v)
		} else {
			err := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.NotFound)
			out.Failed = append(out.Failed, query.Failure[entity.MetricPresetID]{ID: id, Err: err})
		}
	}
	return out, nil
}

// Update changes the fields sent: a field left out stays and a null description is cleared.
func (s *Store) Update(ctx context.Context, id entity.MetricPresetID, in metricpreset.UpdateInput) (metricpreset.MetricPreset, error) {
	return standard.Update(ctx, s.std, s.rows, metricpreset.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each metric preset of items. An item that fails is in Failed
// and does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []metricpreset.UpdateItem) (query.Partial[entity.MetricPresetID, metricpreset.MetricPreset], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row in the request, and returns it as it was.
func (s *Store) Purge(ctx context.Context, id entity.MetricPresetID) (metricpreset.MetricPreset, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.MetricPresetID) (query.Partial[entity.MetricPresetID, metricpreset.MetricPreset], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
