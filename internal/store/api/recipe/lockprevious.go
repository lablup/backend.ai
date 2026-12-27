package recipestore

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// revisionLocks are the users and device models an added revision locks. The new revision
// writes the ids of the verifiers and device models of the one before.
type revisionLocks struct {
	users, models []uuid.UUID
}

// lockedBefore is the recipe as locked: its kind and the revision of the highest number.
type lockedBefore struct {
	kind     recipe.Kind
	previous recipe.SavedRevision
}

// lockPrevious locks the users, the recipe and the rows referred to, in that order as a
// create and a verification do, and reads the revision before under those locks, so that a
// merge or a purge of a device model or a user is either over or waits.
//
// Which users and device models the revision before names is known only by reading it under
// the lock of the recipe, and waiting for one of them there deadlocks with a purge of a user,
// which locks the user and then writes its recipes. So each attempt is a savepoint: one that
// reads a row it has not locked releases all its locks, and the next one takes them in order.
// A write that waits for the recipe, as a soft delete does, may run between two attempts.
func (w addRevisionWrite) lockPrevious(ctx context.Context, tx pgx.Tx) (lockedBefore, error) {
	locks := revisionLocks{models: w.spec.deviceModels()}
	for {
		out, locked, err := w.tryLockPrevious(ctx, tx, &locks)
		if err != nil || locked {
			return out, err
		}
	}
}

// tryLockPrevious is one attempt of lockPrevious. It reports false, with its locks released
// and the rows added to locks, when the revision before names a row that was not locked.
func (w addRevisionWrite) tryLockPrevious(ctx context.Context, tx pgx.Tx, locks *revisionLocks) (lockedBefore, bool, error) {
	var out lockedBefore
	translated := func(err error) error { return db.TranslateError(err, recipe.Type(), errcode.Update) }
	attempt, err := tx.Begin(ctx)
	if err != nil {
		return out, false, translated(err)
	}
	defer func() { _ = attempt.Rollback(context.WithoutCancel(ctx)) }()
	if len(locks.users) > 0 {
		if _, err := w.s.q.LockRecipeUsers(ctx, attempt, locks.users); err != nil {
			return out, false, translated(err)
		}
	}
	locked, err := w.s.lockForRevision(ctx, attempt, w.id)
	if err != nil {
		return out, false, err
	}
	out.kind = recipe.Kind(locked.Kind)
	if err := w.spec.lockReferred(ctx, attempt, locks.models); err != nil {
		return out, false, translate(errcode.Update, err)
	}
	latest, err := w.s.q.GetLatestRevision(ctx, attempt, w.id)
	if err != nil {
		return out, false, translated(err)
	}
	if out.previous, err = w.s.savedRevision(ctx, attempt, out.kind, latest.ID); err != nil {
		return out, false, translated(err)
	}
	if locks.add(out.previous.Supports) {
		return out, false, nil
	}
	if err := attempt.Commit(ctx); err != nil {
		return out, false, translated(err)
	}
	return out, true, nil
}

// add adds the verifiers and device models of the configurations' supports that locks does
// not hold and reports whether there was one.
func (l *revisionLocks) add(supports []recipe.DeviceSupport) bool {
	added := false
	include := func(ids *[]uuid.UUID, id uuid.UUID) {
		if !slices.Contains(*ids, id) {
			*ids, added = append(*ids, id), true
		}
	}
	for _, s := range supports {
		if s.ConfigurationID == nil {
			continue
		}
		if s.VerifiedBy != nil {
			include(&l.users, s.VerifiedBy.UUID())
		}
		if s.DeviceModelID != nil {
			include(&l.models, s.DeviceModelID.UUID())
		}
	}
	return added
}
