package runtimeobject

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/runtimeobject/internal/sqlgen"
)

// Reader is the pool or the transaction a read runs on.
type Reader = sqlgen.DBTX

// Writer reads and writes the observation tables. Build it once with New and share it.
type Writer struct {
	q *sqlgen.Queries
}

// New returns a Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// Register links the external object key to target, in the transaction that decides to
// request the object. The object has no observation yet. A key already linked to the same
// target is left as it is, so the registration is idempotent; created is false then. A key
// linked to another target is a Conflict.
func (w *Writer) Register(ctx context.Context, tx pgx.Tx, key ObjectKey, target entity.RuntimeID) (created bool, err error) {
	_, inserted, err := db.Optional(w.q.InsertRuntimeObject(ctx, tx, sqlgen.InsertRuntimeObjectParams{
		ExternalKind: key.Kind, ExternalID: key.ID, TargetType: string(target.Type), TargetID: target.UUID,
	}))
	switch {
	case err != nil:
		return false, db.TranslateError(fmt.Errorf("register the runtime object %s %s: %w", key.Kind, key.ID, err), target.Type, errcode.Create)
	case inserted:
		return true, nil
	}
	o, err := w.Get(ctx, tx, key)
	if err != nil {
		return false, err
	}
	if o.Target != target {
		return false, errcode.NewEntity(target.Type, errcode.Create, errcode.Conflict).
			WithMsg(fmt.Sprintf("the runtime object %s %s belongs to another target", key.Kind, key.ID))
	}
	return false, nil
}

// Get returns the object with the key. It is a NotFound error when there is none.
func (w *Writer) Get(ctx context.Context, tx Reader, key ObjectKey) (Object, error) {
	r, err := w.q.GetRuntimeObject(ctx, tx, sqlgen.GetRuntimeObjectParams{ExternalKind: key.Kind, ExternalID: key.ID})
	if err != nil {
		return Object{}, db.TranslateError(fmt.Errorf("read the runtime object %s %s: %w", key.Kind, key.ID, err), "runtime_object", errcode.Read)
	}
	return objectOf(r), nil
}

// Record records a report in one transaction: it overwrites the latest values of the
// object only when the observation time, cut to the microseconds the column keeps, is newer
// than the one it has, and adds a row to the
// observation history when the observed state changes. An older or equal report writes
// nothing, and a newer report of the same state updates the latest values only. The object
// row is locked, so two reports of one object apply one after the other.
func (w *Writer) Record(ctx context.Context, tx pgx.Tx, r Report) (ReportResult, error) {
	o, found, err := db.Optional(w.q.LockRuntimeObject(ctx, tx, sqlgen.LockRuntimeObjectParams{ExternalKind: r.Key.Kind, ExternalID: r.Key.ID}))
	if err != nil {
		return ReportResult{}, fmt.Errorf("lock the runtime object %s %s: %w", r.Key.Kind, r.Key.ID, err)
	}
	if !found {
		return ReportResult{}, nil
	}
	res := ReportResult{Found: true, Target: entity.RuntimeID{Type: entity.Type(o.TargetType), UUID: o.TargetID}}
	r.At = r.At.Truncate(time.Microsecond)
	if o.ObservedAt.Valid && !r.At.After(o.ObservedAt.Time) {
		return res, nil
	}
	observed := r.Observed
	if observed == nil {
		observed = []byte("{}")
	}
	at := pgtype.Timestamptz{Time: r.At, Valid: true}
	err = w.q.UpdateRuntimeObjectObservation(ctx, tx, sqlgen.UpdateRuntimeObjectObservationParams{
		ObservedState: pgtype.Text{String: r.State, Valid: true}, ObservedAt: at, Observed: observed, ID: o.ID,
	})
	if err != nil {
		return ReportResult{}, db.TranslateError(fmt.Errorf("update the runtime object %s %s: %w", r.Key.Kind, r.Key.ID, err), res.Target.Type, errcode.Update)
	}
	res.Applied = true
	if o.ObservedState.Valid && o.ObservedState.String == r.State {
		return res, nil
	}
	err = w.q.InsertRuntimeObservation(ctx, tx, sqlgen.InsertRuntimeObservationParams{
		RuntimeObjectID: o.ID, TargetType: o.TargetType, TargetID: o.TargetID, ObservedState: r.State, ObservedAt: at, Observed: observed,
	})
	if err != nil {
		return ReportResult{}, db.TranslateError(fmt.Errorf("add the observation of the runtime object %s %s: %w", r.Key.Kind, r.Key.ID, err), res.Target.Type, errcode.Update)
	}
	res.Changed = true
	return res, nil
}

// Merge adds the keys of the JSON object patch to the latest observed values of the object, in
// one statement, so an observation that arrives meanwhile is not overwritten. The observed state,
// the observation time and the history stay. It is a NotFound error when there is no object.
func (w *Writer) Merge(ctx context.Context, tx pgx.Tx, key ObjectKey, patch []byte) error {
	n, err := w.q.MergeRuntimeObjectObserved(ctx, tx, sqlgen.MergeRuntimeObjectObservedParams{ExternalKind: key.Kind, ExternalID: key.ID, Patch: patch})
	if err != nil {
		return db.TranslateError(fmt.Errorf("merge into the runtime object %s %s: %w", key.Kind, key.ID, err), "runtime_object", errcode.Update)
	}
	if n == 0 {
		return errcode.NewEntity("runtime_object", errcode.Update, errcode.NotFound).WithMsg(fmt.Sprintf("the runtime object %s %s does not exist", key.Kind, key.ID))
	}
	return nil
}

// ByTarget returns the objects linked to target, oldest first.
func (w *Writer) ByTarget(ctx context.Context, tx Reader, target entity.RuntimeID) ([]Object, error) {
	rows, err := w.q.ListRuntimeObjectsByTarget(ctx, tx, sqlgen.ListRuntimeObjectsByTargetParams{TargetType: string(target.Type), TargetID: target.UUID})
	if err != nil {
		return nil, db.TranslateError(fmt.Errorf("read the runtime objects of %s %s: %w", target.Type, target.UUID, err), target.Type, errcode.Read)
	}
	out := make([]Object, 0, len(rows))
	for _, r := range rows {
		out = append(out, objectOf(r))
	}
	return out, nil
}

// PurgeTargets deletes the objects of targets and, with them, their observation history, in
// the transaction that purges the targets. It returns the number of objects deleted.
func (w *Writer) PurgeTargets(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID) (int64, error) {
	if len(targets) == 0 {
		return 0, nil
	}
	p := sqlgen.DeleteRuntimeObjectsByTargetsParams{}
	for _, t := range targets {
		p.TargetTypes = append(p.TargetTypes, string(t.Type))
		p.TargetIds = append(p.TargetIds, t.UUID)
	}
	n, err := w.q.DeleteRuntimeObjectsByTargets(ctx, tx, p)
	if err != nil {
		return 0, db.TranslateError(fmt.Errorf("delete the runtime objects of %d targets: %w", len(targets), err), targets[0].Type, errcode.Purge)
	}
	return n, nil
}

func objectOf(r sqlgen.RuntimeObject) Object {
	o := Object{
		ID:       r.ID,
		Key:      ObjectKey{Kind: r.ExternalKind, ID: r.ExternalID},
		Target:   entity.RuntimeID{Type: entity.Type(r.TargetType), UUID: r.TargetID},
		Observed: slices.Clone(r.Observed),
	}
	if r.ObservedState.Valid {
		o.ObservedState = r.ObservedState.String
	}
	if r.ObservedAt.Valid {
		o.ObservedAt = r.ObservedAt.Time
	}
	return o
}

// ObjectKey names an external object inside its execution environment: its kind (pod,
// service, storage_operation, health_check) and its name.
type ObjectKey struct {
	Kind string
	ID   string
}

// Object is a runtime_objects row: an external object linked to our target and its latest
// observation. ObservedState and ObservedAt are empty before the first report. Observed is
// the JSON the execution environment reported.
type Object struct {
	ID            uuid.UUID
	Key           ObjectKey
	Target        entity.RuntimeID
	ObservedState string
	ObservedAt    time.Time
	Observed      []byte
}

// Observation is a runtime_observations row: the observed state an object changed to.
type Observation struct {
	ID            uuid.UUID
	CreatedAt     time.Time
	ObjectID      uuid.UUID
	Target        entity.RuntimeID
	ObservedState string
	ObservedAt    time.Time
	Observed      []byte
}

// Report is one observation of an external object, as the API receives it. State is the
// observed state converted to a common value.
type Report struct {
	Key      ObjectKey
	State    string
	At       time.Time
	Observed []byte
}

// ReportResult is what recording a Report did.
type ReportResult struct {
	// Found is false when no object has the key; nothing was written.
	Found bool
	// Target is the target of the object.
	Target entity.RuntimeID
	// Applied is true when the latest values were overwritten: the report is newer than the
	// observation the object has.
	Applied bool
	// Changed is true when the observed state differs from the previous one, so an
	// Observation was added. Only an applied report can change it.
	Changed bool
}
