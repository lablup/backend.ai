package history

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/history/internal/sqlgen"
)

// The result of a failed change.
const resultFailure = "failure"

// Writer writes the history rows. Build it once with New and share it.
type Writer struct {
	q *sqlgen.Queries
}

// New returns a Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// DesiredStateChange is a change of the desired_state of an entity. From is
// lifecycle.NoRequest when the entity had no request.
type DesiredStateChange struct {
	Target entity.RuntimeID
	From   lifecycle.DesiredState
	To     lifecycle.DesiredState
}

// StateChange is a change of the state of an entity the API made. From is empty for the
// first state of a created entity (a NULL from_state).
type StateChange struct {
	Target entity.RuntimeID
	From   lifecycle.State
	To     lifecycle.State
}

// RecordDesiredState records a change of the desired_state with the actor of the context. The caller records a change that happened: a change that leaves the value as it
// is has no row (BEP-1095).
func (w *Writer) RecordDesiredState(ctx context.Context, tx pgx.Tx, r DesiredStateChange) error {
	p := sqlgen.InsertDesiredStateChangeParams{
		TargetType: string(r.Target.Type),
		TargetID:   r.Target.UUID,
		FromState:  pgtype.Text{String: string(r.From), Valid: r.From != lifecycle.NoRequest},
		ToState:    string(r.To),
	}
	a, err := actorOf(ctx, r.Target)
	if err != nil {
		return err
	}
	p.ActorType, p.ActorID = a.kind, a.id
	if err := w.q.InsertDesiredStateChange(ctx, tx, p); err != nil {
		return db.TranslateError(
			fmt.Errorf("record the desired_state change on %s %s: %w", r.Target.Type, r.Target.UUID, err), r.Target.Type, errcode.Update)
	}
	return nil
}

// RecordState records a change of the state (a creation, a soft delete, a restore) with the
// actor of the context. The caller records a change that happened.
func (w *Writer) RecordState(ctx context.Context, tx pgx.Tx, r StateChange) error {
	return w.Record(ctx, tx, Changes{States: []StateChange{r}})
}

// Failure is a change of the state that failed: the worker tried From → To and stopped at
// Phase with ErrorCode. From is empty for no state.
type Failure struct {
	Target    entity.RuntimeID
	From      lifecycle.State
	To        lifecycle.State
	Phase     string
	ErrorCode string
	Message   string
}

// Changes are the state rows of one write: the changes that happened and the failures.
type Changes struct {
	States   []StateChange
	Failures []Failure
}

// Record writes the state rows of c with the actor of the context, with one statement for
// the changes and at most three for the failures, whatever their number. A target appears
// at most once in c.
//
// A failure whose target's latest state row is a failure with the same phase, from, to and
// error code raises the attempts of that row and replaces its message; another failure
// writes a row with attempts 1 (BEP-1095). The latest rows are locked, so two writes do not
// raise one row from the same value.
func (w *Writer) Record(ctx context.Context, tx pgx.Tx, c Changes) error {
	if len(c.States) == 0 && len(c.Failures) == 0 {
		return nil
	}
	first := firstTarget(c)
	if err := uniqueTargets(c); err != nil {
		return errcode.NewEntity(first.Type, errcode.Update, errcode.Internal).WithMsg(err.Error())
	}
	a, err := actorOf(ctx, first)
	if err != nil {
		return err
	}
	if err := w.recordStates(ctx, tx, a, c.States); err != nil {
		return db.TranslateError(fmt.Errorf("record %d state changes: %w", len(c.States), err), first.Type, errcode.Update)
	}
	if err := w.recordFailures(ctx, tx, a, c.Failures); err != nil {
		return db.TranslateError(fmt.Errorf("record %d state failures: %w", len(c.Failures), err), first.Type, errcode.Update)
	}
	return nil
}

func (w *Writer) recordStates(ctx context.Context, tx pgx.Tx, a actorColumns, states []StateChange) error {
	if len(states) == 0 {
		return nil
	}
	p := sqlgen.InsertStateChangesParams{ActorType: a.kind, ActorID: a.id}
	for _, r := range states {
		p.TargetTypes = append(p.TargetTypes, string(r.Target.Type))
		p.TargetIds = append(p.TargetIds, r.Target.UUID)
		p.FromStates = append(p.FromStates, string(r.From))
		p.ToStates = append(p.ToStates, string(r.To))
	}
	return w.q.InsertStateChanges(ctx, tx, p)
}

func (w *Writer) recordFailures(ctx context.Context, tx pgx.Tx, a actorColumns, failures []Failure) error {
	if len(failures) == 0 {
		return nil
	}
	sorted := slices.Clone(failures)
	slices.SortFunc(sorted, func(x, y Failure) int { return bytes.Compare(x.Target.UUID[:], y.Target.UUID[:]) })
	lock := sqlgen.LockLatestChangesParams{}
	for _, f := range sorted {
		lock.TargetIds = append(lock.TargetIds, f.Target.UUID)
		lock.TargetTypes = append(lock.TargetTypes, string(f.Target.Type))
	}
	latest, err := w.q.LockLatestChanges(ctx, tx, lock)
	if err != nil {
		return err
	}
	byTarget := make(map[uuid.UUID]sqlgen.LockLatestChangesRow, len(latest))
	for _, l := range latest {
		byTarget[l.TargetID] = l
	}
	raise := sqlgen.RaiseFailuresAttemptsParams{}
	insert := sqlgen.InsertStateFailuresParams{ActorType: a.kind, ActorID: a.id}
	for _, f := range sorted {
		if l, ok := byTarget[f.Target.UUID]; ok && sameFailure(l, f) {
			raise.CreatedAts = append(raise.CreatedAts, l.CreatedAt)
			raise.Ids = append(raise.Ids, l.ID)
			raise.Messages = append(raise.Messages, f.Message)
			continue
		}
		insert.TargetTypes = append(insert.TargetTypes, string(f.Target.Type))
		insert.TargetIds = append(insert.TargetIds, f.Target.UUID)
		insert.FromStates = append(insert.FromStates, string(f.From))
		insert.ToStates = append(insert.ToStates, string(f.To))
		insert.Phases = append(insert.Phases, f.Phase)
		insert.ErrorCodes = append(insert.ErrorCodes, f.ErrorCode)
		insert.Messages = append(insert.Messages, f.Message)
	}
	if len(raise.Ids) > 0 {
		if err := w.q.RaiseFailuresAttempts(ctx, tx, raise); err != nil {
			return err
		}
	}
	if len(insert.TargetIds) > 0 {
		return w.q.InsertStateFailures(ctx, tx, insert)
	}
	return nil
}

// sameFailure reports whether the latest row l is a failure f merges into.
func sameFailure(l sqlgen.LockLatestChangesRow, f Failure) bool {
	return l.Result == resultFailure && l.Phase.String == f.Phase && l.FromState.String == string(f.From) &&
		l.FromState.Valid == (f.From != "") && l.ToState == string(f.To) && l.ErrorCode.String == f.ErrorCode
}

func firstTarget(c Changes) entity.RuntimeID {
	if len(c.States) > 0 {
		return c.States[0].Target
	}
	return c.Failures[0].Target
}

// uniqueTargets rejects a target that appears twice in c.
func uniqueTargets(c Changes) error {
	seen := make(map[uuid.UUID]struct{}, len(c.States)+len(c.Failures))
	add := func(t entity.RuntimeID) error {
		if _, dup := seen[t.UUID]; dup {
			return fmt.Errorf("target %s %s appears twice in one record", t.Type, t.UUID)
		}
		seen[t.UUID] = struct{}{}
		return nil
	}
	for _, r := range c.States {
		if err := add(r.Target); err != nil {
			return err
		}
	}
	for _, f := range c.Failures {
		if err := add(f.Target); err != nil {
			return err
		}
	}
	return nil
}

// actorColumns is the actor_type and actor_id of a row.
type actorColumns struct {
	kind pgtype.Text
	id   uuid.NullUUID
}

// actorOf is the actor of the context as the columns of a row: the requesting user of a
// request, or the worker. A context with no actor is an error, so a write that did not pass
// an entry point is not recorded as the worker.
func actorOf(ctx context.Context, target entity.RuntimeID) (actorColumns, error) {
	a, ok := requestctx.ActorFrom(ctx)
	if !ok {
		return actorColumns{}, errcode.NewEntity(target.Type, errcode.Update, errcode.Internal).WithMsg("the context has no actor")
	}
	kind := pgtype.Text{String: string(a.Kind), Valid: true}
	switch a.Kind {
	case requestctx.ActorKindUser:
		return actorColumns{kind: kind, id: uuid.NullUUID{UUID: a.Requester.ID.UUID(), Valid: true}}, nil
	case requestctx.ActorKindWorker:
		return actorColumns{kind: kind}, nil
	}
	return actorColumns{}, errcode.NewEntity(target.Type, errcode.Update, errcode.Internal).WithMsg("unknown actor kind " + string(a.Kind))
}
