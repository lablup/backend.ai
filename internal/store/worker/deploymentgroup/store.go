package workerdeploymentgroup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deploymentgroup/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff.
const maxExponent = 30

// tokenBytes is the size of the secret of an access token, as of the ones the API makes.
const tokenBytes = 32

// Deployments makes and ends the deployments of the components in the transaction of the
// caller (`workerdeployment.ComponentDeployments`).
type Deployments interface {
	// Create makes the deployment id, its first revision and, for a model deployment, the
	// model deployment and its first model revision from the stored values. A non-empty
	// reason is a refusal that wrote nothing.
	Create(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, spec deployment.DeploymentGroupSpec) (string, error)
	// Terminate requests the termination of the deployment.
	Terminate(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) error
}

// Deps are what New takes.
type Deps struct {
	Pool        *pgxpool.Pool
	Wake        *wakeup.Notifier
	Secrets     *secret.Pool
	Deployments Deployments
}

// Store runs the transitions and the Actions of the deployment groups. Build it with New.
type Store struct {
	deps    Deps
	q       *sqlgen.Queries
	history *history.Writer
	token   *secretcol.Column
}

// New returns a Store on the primary pool.
func New(d Deps) (*Store, error) {
	if d.Pool == nil || d.Wake == nil || d.Deployments == nil {
		return nil, errors.New("worker deployment group store: pool, wake-up notifier and deployments are required")
	}
	token, err := secretcol.NewRowBound(d.Secrets, schema.DeploymentGroupDependenciesToken)
	if err != nil {
		return nil, fmt.Errorf("worker deployment group store: %w", err)
	}
	return &Store{deps: d, q: sqlgen.New(), history: history.New(), token: token}, nil
}

// CurrentGroups returns the rows of the groups of ids that exist.
func (s *Store) CurrentGroups(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) ([]deployment.GroupFact, error) {
	rows, err := s.q.CurrentGroups(ctx, s.deps.Pool, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("read the deployment groups: %w", err)
	}
	out := make([]deployment.GroupFact, len(rows))
	for i, r := range rows {
		out[i] = deployment.GroupFact{ID: r.ID, State: deployment.DeploymentGroupState(r.State), Desired: deployment.DesiredState(r.DesiredState)}
	}
	return out, nil
}

// facts reads the groups of the states of sc with their components.
func (s *Store) facts(ctx context.Context, db sqlgen.DBTX, sc scan) ([]deployment.GroupFact, error) {
	states := make([]string, len(sc.states))
	for i, st := range sc.states {
		states[i] = string(st)
	}
	rows, err := s.q.GroupFacts(ctx, db, sqlgen.GroupFactsParams{
		States: states, Ids: sc.ids, BaseSeconds: sc.backoff.Base.Seconds(), MaxSeconds: sc.backoff.Max.Seconds(),
		MaxExponent: maxExponent, HealthKind: deployment.HealthCheckObjectKind, Healthy: deployment.HealthStateHealthy,
	})
	if err != nil {
		return nil, fmt.Errorf("read the components of the deployment groups: %w", err)
	}
	var out []deployment.GroupFact
	for _, r := range rows {
		if len(out) == 0 || out[len(out)-1].ID != r.GroupID {
			out = append(out, deployment.GroupFact{ID: r.GroupID, State: deployment.DeploymentGroupState(r.GroupState),
				Desired: deployment.DesiredState(r.DesiredState), BackedOff: r.BackedOff})
		}
		g := &out[len(out)-1]
		g.Components = append(g.Components, deployment.ComponentFact{
			ID: r.ComponentID, Name: r.Name, State: deployment.DeploymentGroupComponentState(r.State), DeploymentID: r.DeploymentID,
			DependsOn: r.DependsOn, Ready: r.Ready, WasReady: r.WasReady, Overdue: r.Overdue, Live: r.Live, Ending: r.Ending,
		})
	}
	empty, err := s.q.GroupsWithoutComponents(ctx, db, sqlgen.GroupsWithoutComponentsParams{States: states, Ids: sc.ids})
	if err != nil {
		return nil, fmt.Errorf("read the deployment groups with no component: %w", err)
	}
	for _, r := range empty {
		out = append(out, deployment.GroupFact{ID: r.ID, State: deployment.DeploymentGroupState(r.State), Desired: deployment.DesiredState(r.DesiredState)})
	}
	return out, nil
}

// scan selects the groups in states, of ids when they are set.
type scan struct {
	states  []deployment.DeploymentGroupState
	ids     []uuid.UUID
	backoff deployment.Backoff
}

// GroupCandidates returns at most Limit groups in from, not in Skip, on which phase has work.
func (s *Store) GroupCandidates(ctx context.Context, in deployment.GroupQuery) ([]deploymentgroup.DeploymentGroupID, error) {
	groups, err := s.facts(ctx, s.deps.Pool, scan{states: []deployment.DeploymentGroupState{in.From}, backoff: in.Scan.Backoff})
	if err != nil {
		return nil, err
	}
	var out []deploymentgroup.DeploymentGroupID
	for _, g := range groups {
		if len(out) < in.Scan.Limit && g.Due(in.Phase) && !slices.Contains(in.Scan.Skip, g.ID) {
			out = append(out, g.ID)
		}
	}
	return out, nil
}

// inGroups locks the groups of ids, reads their facts in from and runs fn for each group on
// which phase has work, then returns those ids.
func (s *Store) inGroups(ctx context.Context, q deployment.GroupQuery, ids []deploymentgroup.DeploymentGroupID, fn func(pgx.Tx, deployment.GroupFact) error) ([]deploymentgroup.DeploymentGroupID, error) {
	var done []deploymentgroup.DeploymentGroupID
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		done = nil
		locked, err := s.q.LockGroups(ctx, tx, uuids(ids))
		if err != nil {
			return fmt.Errorf("lock the deployment groups: %w", err)
		}
		list := make([]uuid.UUID, len(locked))
		for i, id := range locked {
			list[i] = id.UUID()
		}
		// A later statement reads what the writers that held the lock left.
		groups, err := s.facts(ctx, tx, scan{states: []deployment.DeploymentGroupState{q.From}, ids: list})
		if err != nil {
			return err
		}
		for _, g := range groups {
			if !g.Due(q.Phase) {
				continue
			}
			if err := fn(tx, g); err != nil {
				return fmt.Errorf("%s of the deployment group %s: %w", q.Phase, g.ID, err)
			}
			done = append(done, g.ID)
		}
		return nil
	})
	return done, err
}

// MoveGroups moves the groups of ids that are in q.From and meet the condition of q.Phase to
// to, records the change and returns the moved ids. A move to failed marks the late
// components failed, a move to ready records its components as ready and a move to
// terminated marks them terminated.
func (s *Store) MoveGroups(ctx context.Context, q deployment.GroupQuery, to deployment.DeploymentGroupState, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	done, err := s.inGroups(ctx, q, ids, func(tx pgx.Tx, g deployment.GroupFact) error {
		change := history.StateChange{Target: g.ID.Runtime(), From: lifecycle.State(q.From), To: lifecycle.State(to)}
		var err error
		switch q.Phase {
		case deployment.PhaseFailGroupCreating:
			late := g.Targets(q.Phase)
			change.Result, change.ErrorCode = history.ResultFailure, "dependency_timeout"
			change.Message = fmt.Sprintf("the component %q was not ready within the dependency timeout", late[0].Name)
			err = s.setComponents(ctx, tx, late, deployment.ComponentFailed)
		case deployment.PhaseFinishGroupCreating:
			err = s.q.MarkComponentsReady(ctx, tx, componentIDs(g.Components))
		case deployment.PhaseFinishTerminating:
			err = s.setComponents(ctx, tx, g.Components, deployment.ComponentTerminated)
		}
		if err != nil {
			return err
		}
		if err := s.q.MoveGroups(ctx, tx, sqlgen.MoveGroupsParams{Ids: []uuid.UUID{g.ID.UUID()}, ToState: string(to)}); err != nil {
			return err
		}
		return s.history.Record(ctx, tx, history.Changes{States: []history.StateChange{change}})
	})
	// The new state has Actions of its own.
	if err == nil && len(done) > 0 {
		s.deps.Wake.Notify(deploymentgroup.Kind{}.Type())
	}
	return done, err
}

func (s *Store) setComponents(ctx context.Context, tx pgx.Tx, components []deployment.ComponentFact, state deployment.DeploymentGroupComponentState) error {
	return s.q.SetComponentState(ctx, tx, sqlgen.SetComponentStateParams{Ids: componentIDs(components), State: string(state)})
}

// MarkReady records the ready components of the ready groups of ids.
func (s *Store) MarkReady(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	q := deployment.GroupQuery{Phase: deployment.PhaseMarkReady, From: deployment.DeploymentGroupReady}
	return s.inGroups(ctx, q, ids, func(tx pgx.Tx, g deployment.GroupFact) error {
		return s.q.MarkComponentsReady(ctx, tx, componentIDs(g.Targets(q.Phase)))
	})
}

// FailComponents marks failed the late components of the ready groups of ids.
func (s *Store) FailComponents(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	q := deployment.GroupQuery{Phase: deployment.PhaseFailComponents, From: deployment.DeploymentGroupReady}
	return s.inGroups(ctx, q, ids, func(tx pgx.Tx, g deployment.GroupFact) error {
		return s.setComponents(ctx, tx, g.Targets(q.Phase), deployment.ComponentFailed)
	})
}

// EndComponents requests the termination of the deployments of the components of the groups
// of ids in from that are due, and deletes a removed component whose deployment ended, with
// its access tokens.
func (s *Store) EndComponents(ctx context.Context, from deployment.DeploymentGroupState, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	q := deployment.GroupQuery{Phase: deployment.PhaseEndComponents, From: from}
	done, err := s.inGroups(ctx, q, ids, func(tx pgx.Tx, g deployment.GroupFact) error {
		for _, c := range g.Targets(q.Phase) {
			if c.Live {
				if err := s.deps.Deployments.Terminate(ctx, tx, c.DeploymentID); err != nil {
					return err
				}
				continue
			}
			err := s.q.DeleteComponentTokens(ctx, tx, sqlgen.DeleteComponentTokensParams{
				ComponentID: c.ID, DeploymentID: c.DeploymentID, DeploymentGroupID: &g.ID})
			if err != nil {
				return fmt.Errorf("delete the access tokens of %q: %w", c.Name, err)
			}
			if err := s.q.DeleteComponent(ctx, tx, c.ID); err != nil {
				return fmt.Errorf("delete the component %q: %w", c.Name, err)
			}
		}
		return nil
	})
	if err == nil && len(done) > 0 {
		s.deps.Wake.Notify(deployment.Type())
	}
	return done, err
}

// CreateComponents makes the deployments of the components of the groups of ids in from whose
// dependencies are ready, each in its own transaction under the lock of the group. A
// component that is not made writes a failure row of the group and does not stop the others.
func (s *Store) CreateComponents(ctx context.Context, from deployment.DeploymentGroupState, ids []deploymentgroup.DeploymentGroupID) (deployment.ComponentsCreated, error) {
	var out deployment.ComponentsCreated
	q := deployment.GroupQuery{Phase: deployment.PhaseCreateComponents, From: from}
	groups, err := s.facts(ctx, s.deps.Pool, scan{states: []deployment.DeploymentGroupState{from}, ids: uuids(ids)})
	if err != nil {
		return out, err
	}
	for _, g := range groups {
		var reasons []string
		made := false
		for _, c := range g.Targets(q.Phase) {
			reason, err := s.createComponent(ctx, q, g.ID, c.ID)
			if err != nil {
				slog.ErrorContext(ctx, "component not made", "deployment_group_id", g.ID, "component", c.Name, "error", err)
				reason = "its deployment could not be made"
			}
			if reason != "" {
				reasons = append(reasons, fmt.Sprintf("%s: %s", c.Name, reason))
				continue
			}
			made = true
		}
		if len(reasons) > 0 {
			if err := s.recordRejection(ctx, g.ID, from, reasons); err != nil {
				return out, err
			}
			out.Failed = append(out.Failed, g.ID)
		} else if made {
			out.Done = append(out.Done, g.ID)
		}
	}
	if len(out.Done) > 0 {
		s.deps.Wake.Notify(deployment.Type())
	}
	return out, nil
}

func (s *Store) recordRejection(ctx context.Context, id deploymentgroup.DeploymentGroupID, state deployment.DeploymentGroupState, reasons []string) error {
	return pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		return s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{{
			Target: id.Runtime(), State: lifecycle.State(state), Phase: deployment.PhaseCreateComponents,
			ErrorCode: deployment.CodeComponentRejected, Message: fmt.Sprint(reasons),
		}}})
	})
}

// createComponent makes one component when it is still due under the lock of its group. It
// returns the reason of a refusal.
func (s *Store) createComponent(ctx context.Context, q deployment.GroupQuery, group deploymentgroup.DeploymentGroupID, component uuid.UUID) (string, error) {
	var reason string
	_, err := s.inGroups(ctx, q, []deploymentgroup.DeploymentGroupID{group}, func(tx pgx.Tx, g deployment.GroupFact) error {
		i := slices.IndexFunc(g.Targets(q.Phase), func(c deployment.ComponentFact) bool { return c.ID == component })
		if i < 0 {
			return nil
		}
		c := g.Targets(q.Phase)[i]
		raw, err := s.q.ComponentSpec(ctx, tx, c.ID)
		if err != nil {
			return fmt.Errorf("read the stored values: %w", err)
		}
		var spec deployment.DeploymentGroupSpec
		if err := json.Unmarshal(raw, &spec); err != nil || spec.Version != deployment.DeploymentGroupSpecVersion {
			reason = "its stored values cannot be read"
			return nil
		}
		if reason, err = s.deps.Deployments.Create(ctx, tx, c.DeploymentID, spec); err != nil || reason != "" {
			return err
		}
		if err := s.issueTokens(ctx, tx, group, c.ID); err != nil {
			return err
		}
		return s.setComponents(ctx, tx, []deployment.ComponentFact{c}, deployment.ComponentCreated)
	})
	return reason, err
}

// issueTokens makes one access token for each dependency of the component, on the deployment
// it depends on, and keeps it encrypted in the dependency. The token is "<row id>.<secret>"
// and only the SHA-256 of the secret is with the token row, as the API makes them.
func (s *Store) issueTokens(ctx context.Context, tx pgx.Tx, group deploymentgroup.DeploymentGroupID, component uuid.UUID) error {
	dependencies, err := s.q.ComponentDependencies(ctx, tx, component)
	if err != nil {
		return fmt.Errorf("read the dependencies: %w", err)
	}
	for _, d := range dependencies {
		raw := make([]byte, tokenBytes)
		if _, err := rand.Read(raw); err != nil {
			return fmt.Errorf("make an access token: %w", err)
		}
		text := base64.RawURLEncoding.EncodeToString(raw)
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("make an access token id: %w", err)
		}
		hash := sha256.Sum256([]byte(text))
		stored, err := s.token.EncryptFor(ctx, d.ID, id.String()+"."+text)
		if err != nil {
			return fmt.Errorf("encrypt an access token: %w", err)
		}
		err = s.q.InsertGroupAccessToken(ctx, tx, sqlgen.InsertGroupAccessTokenParams{
			ID: id, DeploymentID: d.DeploymentID, TokenHash: hash[:], DeploymentGroupID: &group})
		if err != nil {
			return fmt.Errorf("write an access token: %w", err)
		}
		err = s.q.SetDependencyToken(ctx, tx, sqlgen.SetDependencyTokenParams{
			ID: d.ID, AccessTokenID: uuid.NullUUID{UUID: id, Valid: true}, Token: pgtype.Text{String: stored, Valid: true}})
		if err != nil {
			return fmt.Errorf("keep an access token: %w", err)
		}
	}
	return nil
}

func uuids(ids []deploymentgroup.DeploymentGroupID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

func componentIDs(components []deployment.ComponentFact) []uuid.UUID {
	out := make([]uuid.UUID, len(components))
	for i, c := range components {
		out[i] = c.ID
	}
	return out
}
