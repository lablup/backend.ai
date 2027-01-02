package workerproject

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/project/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// Row is the state and the purge request of one project.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Deployments ends a deployment in the transaction of the caller
// (`workerdeployment.ComponentDeployments`).
type Deployments interface {
	// Terminate requests the termination of the deployment.
	Terminate(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) error
}

// Sessions ends sessions in the transaction of the caller (`workersession.ReplicaSessions`).
type Sessions interface {
	// Terminate requests the end of the sessions.
	Terminate(ctx context.Context, tx pgx.Tx, ids []entity.SessionID, force bool) error
}

const defaultDeleteBatch = 100

// Options tunes the store. A zero field takes its default.
type Options struct {
	// DeleteBatch is the most rows one transaction of DeleteDeployments and DeleteSessions
	// deletes. Default 100.
	DeleteBatch int
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.DeleteBatch < 0 {
		return Options{}, fmt.Errorf("worker project store options must not be negative: %+v", o)
	}
	o.DeleteBatch = cmp.Or(o.DeleteBatch, defaultDeleteBatch)
	return o, nil
}

// Deps are what New takes.
type Deps struct {
	Pool        *pgxpool.Pool
	Wake        *wakeup.Notifier
	Deployments Deployments
	Sessions    Sessions
}

// Store runs the purge of the projects. Build it with New.
type Store struct {
	deps    Deps
	q       *sqlgen.Queries
	graph   *graph.Writer
	history *history.Writer
	claim   *ingressclaim.Writer
	opts    Options
}

// New returns a Store on the primary pool.
func New(d Deps, o Options) (*Store, error) {
	if d.Pool == nil || d.Wake == nil || d.Deployments == nil || d.Sessions == nil {
		return nil, errors.New("worker project store: pool, wake-up notifier, deployments and sessions are required")
	}
	o, err := o.Complete()
	if err != nil {
		return nil, err
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	return &Store{deps: d, q: sqlgen.New(), graph: graph.New(), history: history.New(), claim: claim, opts: o}, nil
}

// Current returns the rows of the projects of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.ProjectID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.deps.Pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the projects: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{
			ID:      r.ID.Runtime(),
			State:   lifecycle.State(r.State),
			Desired: lifecycle.DesiredState(r.DesiredState),
		})
	}
	return out, nil
}

// BeginPurgeCandidates returns at most limit deleted projects whose purge is requested and whose
// last failure row of the phase begin_purge, after the last state change, is not within the
// backoff of base, at most maximum.
func (s *Store) BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ProjectID, error) {
	ids, err := s.q.BeginPurgeCandidates(ctx, s.deps.Pool, sqlgen.BeginPurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the projects to begin the purge of: %w", err)
	}
	return ids, nil
}

// BeginPurgeOwnedCandidates returns at most limit ready projects whose purge an owner requested,
// with the backoff of BeginPurgeCandidates.
func (s *Store) BeginPurgeOwnedCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ProjectID, error) {
	ids, err := s.q.BeginPurgeOwnedCandidates(ctx, s.deps.Pool, sqlgen.BeginPurgeOwnedCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the owned projects to begin the purge of: %w", err)
	}
	return ids, nil
}

// PurgeCandidates returns at most limit purging projects that no child names and whose last
// failure row of the phase purge, after the last state change, is not within the backoff of
// base, at most maximum.
func (s *Store) PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ProjectID, error) {
	ids, err := s.q.PurgeCandidates(ctx, s.deps.Pool, sqlgen.PurgeCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the projects to purge: %w", err)
	}
	return ids, nil
}

// BeginPurge moves the deleted projects of ids whose purge is requested to purging, records the
// moves and returns the moved ids.
func (s *Store) BeginPurge(ctx context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	var moved []entity.ProjectID
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurge(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("begin the purge of the projects: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, lifecycle.StateDeleted, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// BeginPurgeOwned moves the ready projects of ids whose purge an owner requested to purging, sets
// deleted_at, records the moves and returns the moved ids.
func (s *Store) BeginPurgeOwned(ctx context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	var moved []entity.ProjectID
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var err error
		moved, err = s.q.BeginPurgeOwned(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("begin the purge of the projects: %w", err)
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes(moved, lifecycle.StateReady, lifecycle.StatePurging)})
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// Purge deletes the purging projects of ids that no child names, with their permission graph
// nodes, and records the deletions.
func (s *Store) Purge(ctx context.Context, ids []entity.ProjectID) (project.PurgeResult, error) {
	var res project.PurgeResult
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.purge(ctx, tx, ids)
		return err
	})
	if err != nil {
		return project.PurgeResult{}, err
	}
	return res, nil
}

func (s *Store) purge(ctx context.Context, tx pgx.Tx, ids []entity.ProjectID) (project.PurgeResult, error) {
	locked, err := s.q.LockPurging(ctx, tx, uuids(ids))
	if err != nil {
		return project.PurgeResult{}, fmt.Errorf("lock the purging projects: %w", err)
	}
	waiting, err := s.q.WithChildren(ctx, tx, uuids(locked))
	if err != nil {
		return project.PurgeResult{}, fmt.Errorf("find the projects with children: %w", err)
	}
	var purged []entity.ProjectID
	for _, id := range without(locked, waiting) {
		ok, err := row.Purge(ctx, s.graph, tx, purger{q: s.q, graph: s.graph, id: id})
		if err != nil {
			return project.PurgeResult{}, err
		}
		if ok {
			purged = append(purged, id)
		}
	}
	to := lifecycle.State(lifecycle.DesiredPurged)
	if err := s.history.Record(ctx, tx, history.Changes{States: changes(purged, lifecycle.StatePurging, to)}); err != nil {
		return project.PurgeResult{}, err
	}
	return project.PurgeResult{Purged: purged, WithChildren: waiting}, nil
}

func changes(ids []entity.ProjectID, from, to lifecycle.State) []history.StateChange {
	out := make([]history.StateChange, 0, len(ids))
	for _, id := range ids {
		out = append(out, history.StateChange{Target: id.Runtime(), From: from, To: to})
	}
	return out
}

func without(ids, drop []entity.ProjectID) []entity.ProjectID {
	skip := make(map[entity.ProjectID]struct{}, len(drop))
	for _, id := range drop {
		skip[id] = struct{}{}
	}
	out := make([]entity.ProjectID, 0, len(ids))
	for _, id := range ids {
		if _, ok := skip[id]; !ok {
			out = append(out, id)
		}
	}
	return out
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}

func uuids(ids []entity.ProjectID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

// purger deletes one locked project for row.Purge. It has no guard and no conflict: Purge passes
// only the rows it locked in purging and found without children.
type purger struct {
	q     *sqlgen.Queries
	graph *graph.Writer
	id    entity.ProjectID
}

// Purge deletes the session groups, the session templates, the recipes, the vfolder auto mounts
// and the auto generated files of the project with their nodes, then the row.
func (p purger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	owned, err := p.deleteOwned(ctx, tx)
	if err != nil {
		return false, err
	}
	for _, id := range owned {
		if err := p.graph.Teardown(ctx, tx, id); err != nil {
			return false, err
		}
	}
	n, err := p.q.DeleteProject(ctx, tx, p.id)
	if err != nil {
		return false, fmt.Errorf("delete the project %s: %w", p.id, err)
	}
	return n == 1, nil
}

// deleteOwned deletes the rows that have a node of their own and returns the nodes.
func (p purger) deleteOwned(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	groups, err := p.q.DeleteProjectSessionGroups(ctx, tx, p.id)
	if err != nil {
		return nil, fmt.Errorf("delete the session groups of the project %s: %w", p.id, err)
	}
	templates, err := p.q.DeleteProjectSessionTemplates(ctx, tx, &p.id)
	if err != nil {
		return nil, fmt.Errorf("delete the session templates of the project %s: %w", p.id, err)
	}
	mounts, err := p.q.DeleteProjectAutoMounts(ctx, tx, &p.id)
	if err != nil {
		return nil, fmt.Errorf("delete the vfolder auto mounts of the project %s: %w", p.id, err)
	}
	files, err := p.q.DeleteProjectAutoGeneratedFiles(ctx, tx, p.id.UUID())
	if err != nil {
		return nil, fmt.Errorf("delete the auto generated files of the project %s: %w", p.id, err)
	}
	recipes, err := p.q.DeleteProjectRecipes(ctx, tx, &p.id)
	if err != nil {
		return nil, fmt.Errorf("delete the recipes of the project %s: %w", p.id, err)
	}
	out := nodes(groups, templates, mounts, files)
	for _, id := range recipes {
		out = append(out, id.Runtime())
	}
	return out, nil
}

func (p purger) Target() entity.RuntimeID { return p.id.Runtime() }

func (p purger) Guards() []row.Guard { return nil }

func (p purger) Conflicts() []row.Conflict { return nil }

// nodes returns the node of each id.
func nodes(groups []entity.SessionGroupID, templates []entity.SessionTemplateID, mounts []entity.VFolderAutoMountID, files []entity.AutoGeneratedFileID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(groups)+len(templates)+len(mounts)+len(files))
	for _, id := range groups {
		out = append(out, id.Runtime())
	}
	for _, id := range templates {
		out = append(out, id.Runtime())
	}
	for _, id := range mounts {
		out = append(out, id.Runtime())
	}
	for _, id := range files {
		out = append(out, id.Runtime())
	}
	return out
}
