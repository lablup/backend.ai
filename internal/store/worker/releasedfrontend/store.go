package workerreleasedfrontend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressrules "github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend/internal/sqlgen"
)

// Store reads and removes the releasing ingress frontends. Build it with New.
type Store struct {
	wake  Waker
	pool  *pgxpool.Pool
	q     *sqlgen.Queries
	claim *ingressclaim.Writer
	// objects writes runtime_objects.
	objects *runtimeobject.Writer
}

// Waker marks the Machine of a type; *wakeup.Notifier implements it.
type Waker interface {
	Notify(t entity.Type)
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool, wake Waker) (*Store, error) {
	if pool == nil || wake == nil {
		return nil, errors.New("worker released frontend store: pool and wake are required")
	}
	claim, err := ingressclaim.New(ingressrules.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	return &Store{wake: wake, pool: pool, q: sqlgen.New(), claim: claim, objects: runtimeobject.New()}, nil
}

// Due returns at most limit frontends that are releasing for grace or longer.
func (s *Store) Due(ctx context.Context, grace time.Duration, limit int) ([]ingressrules.Released, error) {
	rows, err := s.q.ListReleasedFrontends(ctx, s.pool, sqlgen.ListReleasedFrontendsParams{
		Grace: pgtype.Interval{Microseconds: grace.Microseconds(), Valid: true}, Lim: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the releasing frontends: %w", err)
	}
	out := make([]ingressrules.Released, len(rows))
	for i, r := range rows {
		out[i] = ingressrules.Released{
			Frontend: r.ID, EnvironmentID: r.ExecutionEnvironmentID,
		}
	}
	return out, nil
}

// Remove deletes the releasing frontend, whose routes are deleted, and wakes the session or the
// deployment Machine when the addresses of other frontends have to be written again.
func (s *Store) Remove(ctx context.Context, id ingressfrontend.FrontendID) error {
	var pended entity.Type
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		pended, err = s.claim.RemoveReleased(ctx, tx, id.UUID(), targets{})
		return err
	})
	if err != nil {
		return fmt.Errorf("remove the ingress frontend %s: %w", id, err)
	}
	if pended != "" {
		s.wake.Notify(pended)
	}
	return nil
}

// The record of the app Service of a replica group in runtime_objects.
const (
	serviceKind   = "app_service"
	serviceDelete = "deleted"
	serviceFailed = "delete_failed"
)

// DueGroups returns at most limit replica groups whose app Service is to be deleted: those
// terminating or terminated for grace or longer that no route sends to, and the purged ones. It
// first drops the records of the purged ones whose execution environment is deleted.
func (s *Store) DueGroups(ctx context.Context, grace time.Duration, limit int) ([]ingressrules.EndedGroup, error) {
	if err := s.q.DeleteLostServiceRecords(ctx, s.pool, serviceKind); err != nil {
		return nil, fmt.Errorf("drop the records of the deleted execution environments: %w", err)
	}
	rows, err := s.q.ListEndedGroups(ctx, s.pool, sqlgen.ListEndedGroupsParams{
		Kind: serviceKind, Deleted: serviceDelete,
		Grace: pgtype.Interval{Microseconds: grace.Microseconds(), Valid: true}, Lim: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the ended replica groups: %w", err)
	}
	out := make([]ingressrules.EndedGroup, len(rows))
	for i, r := range rows {
		out[i] = ingressrules.EndedGroup{ID: r.ID, EnvironmentID: r.ExecutionEnvironmentID}
	}
	return out, nil
}

// RecordGroup records whether the app Service of the group was deleted. The record of a purged
// group goes once it is, also of one purged while it was deleted.
func (s *Store) RecordGroup(ctx context.Context, group ingressrules.EndedGroup, deleted bool) error {
	key := runtimeobject.ObjectKey{Kind: serviceKind, ID: group.ID.String()}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Locked before the record: a purge takes the group first too.
		found, err := s.q.LockServiceGroup(ctx, tx, group.ID)
		if err != nil {
			return err
		}
		if deleted && len(found) == 0 {
			return s.objects.Delete(ctx, tx, key)
		}
		target := entity.RuntimeID{Type: deployment.ReplicaGroupKind{}.Type(), UUID: group.ID}
		if _, err := s.objects.Register(ctx, tx, key, target); err != nil {
			return err
		}
		// Written each time: a purge reads it from here once the group is gone.
		observed, err := json.Marshal(serviceRecord{EnvironmentID: group.EnvironmentID})
		if err != nil {
			return err
		}
		state := serviceFailed
		if deleted {
			state = serviceDelete
		}
		_, err = s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: state, At: time.Now(), Observed: observed})
		return err
	})
	if err != nil {
		return fmt.Errorf("record the app Service of the replica group %s: %w", group.ID, err)
	}
	return nil
}

// serviceRecord is what the record of an app Service keeps of where it is.
type serviceRecord struct {
	EnvironmentID *entity.ExecutionEnvironmentID `json:"execution_environment_id"`
}

// The record of the Service of the apps of a session in runtime_objects, which the session store
// registers before the write of an address.
const sessionServiceKind = "session_app_service"

// DueSessions returns at most limit sessions whose app Service is to be deleted: those finished
// for grace or longer with no ingress frontend left.
func (s *Store) DueSessions(ctx context.Context, grace time.Duration, limit int) ([]ingressrules.EndedSession, error) {
	rows, err := s.q.ListEndedSessionServices(ctx, s.pool, sqlgen.ListEndedSessionServicesParams{
		Kind: sessionServiceKind, Grace: pgtype.Interval{Microseconds: grace.Microseconds(), Valid: true}, Lim: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the Services of the ended sessions: %w", err)
	}
	out := make([]ingressrules.EndedSession, len(rows))
	for i, r := range rows {
		out[i] = ingressrules.EndedSession{ID: r.ID, EnvironmentID: r.ExecutionEnvironmentID}
	}
	return out, nil
}

// RecordSession drops the record of a deleted Service, so that the retention can purge the
// session. A failed deletion is recorded, which puts the session behind the others; a record that
// is gone is not made again.
func (s *Store) RecordSession(ctx context.Context, session ingressrules.EndedSession, deleted bool) error {
	key := runtimeobject.ObjectKey{Kind: sessionServiceKind, ID: session.ID.String()}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if deleted {
			return s.objects.Delete(ctx, tx, key)
		}
		_, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: serviceFailed, At: time.Now()})
		return err
	})
	if err != nil {
		return fmt.Errorf("record the app Service of the session %s: %w", session.ID, err)
	}
	return nil
}

// targets judges the end of a session or a deployment by the rules of the domain.
type targets struct{}

func (targets) Ended(target entity.Type, state string) bool {
	switch target {
	case entity.SessionKind{}.Type():
		return session.State(state).Finished()
	case entity.DeploymentKind{}.Type():
		return deployment.State(state) == deployment.StateTerminated
	}
	return false
}

// Defer puts the releasing frontend behind the others.
func (s *Store) Defer(ctx context.Context, id ingressfrontend.FrontendID) error {
	if err := s.q.DeferReleasedFrontend(ctx, s.pool, id); err != nil {
		return fmt.Errorf("defer the ingress frontend %s: %w", id, err)
	}
	return nil
}
