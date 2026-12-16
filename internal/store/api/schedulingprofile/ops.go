package schedulingprofilestore

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a scheduling profile and its permission graph node. The gate is the global
// create. A name in use is a conflict, and a scheduler or an agent selector that is not
// registered, or settings it does not take, is invalid input.
func (s *Store) Create(ctx context.Context, in schedulingprofile.CreateInput) (schedulingprofile.Profile, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the profile it made.
type createWrite struct {
	s  *Store
	in schedulingprofile.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: schedulingprofile.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (schedulingprofile.Profile, error) {
	if err := w.in.Validate(w.s.kinds); err != nil {
		return schedulingprofile.Profile{}, err
	}
	return row.Create(ctx, w.s.std.Graph, tx, createSpec(w))
}

func (createWrite) AuditTargets(p schedulingprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{p.ID.Runtime()}
}

// Get returns a scheduling profile, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.SchedulingProfileID) (schedulingprofile.Profile, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each profile of ids. One the acting user cannot read or that does not exist
// is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.SchedulingProfileID) (query.Partial[entity.SchedulingProfileID, schedulingprofile.Profile], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays. A change of the scheduler or
// the agent selector checks the settings of the profile against the new kind when the input
// sends none. The weights of the slots are changed by ReplaceWeights. The gate is the global
// update, which only a superadmin passes.
func (s *Store) Update(ctx context.Context, id entity.SchedulingProfileID, in schedulingprofile.UpdateInput) (schedulingprofile.Profile, error) {
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update.
type updateWrite struct {
	s  *Store
	id entity.SchedulingProfileID
	in schedulingprofile.UpdateInput
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: schedulingprofile.UpdateOperation()}
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (schedulingprofile.Profile, error) {
	cur, err := w.s.lock(ctx, tx, w.id, errcode.Update)
	if err != nil {
		return schedulingprofile.Profile{}, err
	}
	if err := w.in.Validate(w.s.kinds, cur); err != nil {
		return schedulingprofile.Profile{}, err
	}
	if w.in.IsEmpty() {
		return cur, nil
	}
	u, err := row.Update(ctx, tx, updateSpec(w))
	if err != nil {
		return schedulingprofile.Profile{}, err
	}
	if u.Change == row.Missing {
		return schedulingprofile.Profile{}, errcode.NewEntity(schedulingprofile.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

func (w updateWrite) AuditTargets(schedulingprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

// lock locks the row of id and reads it. A row that does not exist is NotFound with op.
func (s *Store) lock(ctx context.Context, tx pgx.Tx, id entity.SchedulingProfileID, op errcode.Operation) (schedulingprofile.Profile, error) {
	if _, err := s.q.LockSchedulingProfile(ctx, tx, id); err != nil {
		return schedulingprofile.Profile{}, db.TranslateError(err, schedulingprofile.Type(), op)
	}
	return s.rows.Read(ctx, tx, id, op)
}

// ReplaceWeights replaces the weights of the slots of the fair share: the list is the whole
// set, and a slot that is left out loses its weight. A slot name that is not a resource slot
// type is invalid input. The gate is the global update.
func (s *Store) ReplaceWeights(ctx context.Context, id entity.SchedulingProfileID, in schedulingprofile.ReplaceWeightsInput) (schedulingprofile.Profile, error) {
	return pipeline.Write(ctx, s.std.Pipeline, weightsWrite{s: s, id: id, in: in})
}

// weightsWrite is the write of ReplaceWeights.
type weightsWrite struct {
	s  *Store
	id entity.SchedulingProfileID
	in schedulingprofile.ReplaceWeightsInput
}

func (weightsWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: schedulingprofile.ReplaceWeightsOperation()}
}

func (w weightsWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (schedulingprofile.Profile, error) {
	if err := w.in.Validate(); err != nil {
		return schedulingprofile.Profile{}, err
	}
	if _, err := w.s.lock(ctx, tx, w.id, errcode.Update); err != nil {
		return schedulingprofile.Profile{}, err
	}
	names := make([]string, len(w.in.Weights))
	weights := make([]string, len(w.in.Weights))
	for i, v := range w.in.Weights {
		names[i], weights[i] = v.SlotName, v.Weight
	}
	if err := w.s.checkSlots(ctx, tx, names); err != nil {
		return schedulingprofile.Profile{}, err
	}
	if err := w.s.q.DeleteSchedulingProfileWeights(ctx, tx, w.id); err != nil {
		return schedulingprofile.Profile{}, db.TranslateError(err, schedulingprofile.Type(), errcode.Update)
	}
	if len(names) > 0 {
		if _, err := w.s.q.InsertSchedulingProfileWeights(ctx, tx, insertWeights(w.id, names, weights)); err != nil {
			return schedulingprofile.Profile{}, db.TranslateError(err, schedulingprofile.Type(), errcode.Update)
		}
	}
	u, err := row.Update(ctx, tx, touchSpec{s: w.s, id: w.id})
	if err != nil {
		return schedulingprofile.Profile{}, err
	}
	return u.Value, nil
}

func (w weightsWrite) AuditTargets(schedulingprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

// checkSlots answers invalid input for the first name that is not a resource slot type.
func (s *Store) checkSlots(ctx context.Context, tx pgx.Tx, names []string) error {
	if len(names) == 0 {
		return nil
	}
	found, err := s.q.ExistingSlotNames(ctx, tx, names)
	if err != nil {
		return db.TranslateError(err, schedulingprofile.Type(), errcode.Update)
	}
	for _, n := range names {
		if !slices.Contains(found, n) {
			return schedulingprofile.UnknownSlot(n)
		}
	}
	return nil
}

// Purge deletes a scheduling profile at once and returns it as it was. A resource group that
// names it is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.SchedulingProfileID) (schedulingprofile.Profile, error) {
	return pipeline.Write(ctx, s.std.Pipeline, purgeWrite{s: s, id: id})
}

// purgeWrite is the write of Purge.
type purgeWrite struct {
	s  *Store
	id entity.SchedulingProfileID
}

func (purgeWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: schedulingprofile.PurgeOperation()}
}

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (schedulingprofile.Profile, error) {
	cur, err := w.s.lock(ctx, tx, w.id, errcode.Purge)
	if err != nil {
		return schedulingprofile.Profile{}, err
	}
	deleted, err := row.Purge(ctx, w.s.std.Graph, tx, purgeSpec{q: w.s.q, id: w.id})
	if err != nil {
		return schedulingprofile.Profile{}, err
	}
	if !deleted {
		return schedulingprofile.Profile{}, errcode.NewEntity(schedulingprofile.Type(), errcode.Purge, errcode.NotFound)
	}
	return cur, nil
}

func (w purgeWrite) AuditTargets(schedulingprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}
