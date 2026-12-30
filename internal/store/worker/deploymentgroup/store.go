package workerdeploymentgroup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deploymentgroup/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff.
const maxExponent = 30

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

	addresses *ingressaddress.Reader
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
	return &Store{deps: d, q: sqlgen.New(), history: history.New(), token: token, addresses: ingressaddress.New()}, nil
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

// scan selects at most limit groups in state, of ids when they are set and not in skip. due
// keeps the ones on which phase has work; backoff is for the failures of phase.
type scan struct {
	state   deployment.DeploymentGroupState
	phase   string
	due     bool
	ids     []uuid.UUID
	skip    []uuid.UUID
	limit   int
	backoff deployment.Backoff
}

// facts reads the groups sc selects with their components.
func (s *Store) facts(ctx context.Context, db sqlgen.DBTX, sc scan) ([]deployment.GroupFact, error) {
	params := sqlgen.GroupFactsParams{
		State: string(sc.state), Phase: sc.phase, Ids: sc.ids, Skip: sc.skip, Lim: int32(min(sc.limit, math.MaxInt32)),
		BaseSeconds: sc.backoff.Base.Seconds(), MaxSeconds: sc.backoff.Max.Seconds(), MaxExponent: maxExponent,
		HealthKind: deployment.HealthCheckObjectKind, Healthy: deployment.HealthStateHealthy,
	}
	if params.Skip == nil {
		params.Skip = []uuid.UUID{}
	}
	if sc.due {
		params.Due = sc.phase
	}
	var err error
	if params.Addressed, err = s.addressed(ctx, db, params); err != nil {
		return nil, err
	}
	rows, err := s.q.GroupFacts(ctx, db, params)
	if err != nil {
		return nil, fmt.Errorf("read the components of the deployment groups: %w", err)
	}
	out := make([]deployment.GroupFact, len(rows))
	for i, r := range rows {
		out[i] = deployment.GroupFact{ID: r.ID, State: deployment.DeploymentGroupState(r.State),
			Desired: deployment.DesiredState(r.DesiredState), BackedOff: r.BackedOff}
		if err := json.Unmarshal(r.Components, &out[i].Components); err != nil {
			return nil, fmt.Errorf("read the components of the deployment group %s: %w", r.ID, err)
		}
	}
	return out, nil
}

// addressed returns the deployments depended on in the groups of p that have a public URL.
func (s *Store) addressed(ctx context.Context, db sqlgen.DBTX, p sqlgen.GroupFactsParams) ([]uuid.UUID, error) {
	depended, err := s.q.DependedDeployments(ctx, db, sqlgen.DependedDeploymentsParams{State: p.State, Ids: p.Ids, Skip: p.Skip})
	if err != nil {
		return nil, fmt.Errorf("read the deployments depended on: %w", err)
	}
	ids := make([]uuid.UUID, len(depended))
	for i, id := range depended {
		ids[i] = id.UUID()
	}
	urls, err := s.publicURLs(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	return slices.AppendSeq(make([]uuid.UUID, 0, len(urls)), maps.Keys(urls)), nil
}

// GroupCandidates returns at most Limit groups in from, not in Skip, on which phase has work.
func (s *Store) GroupCandidates(ctx context.Context, in deployment.GroupQuery) ([]deploymentgroup.DeploymentGroupID, error) {
	groups, err := s.facts(ctx, s.deps.Pool, scan{state: in.From, phase: in.Phase, due: true,
		skip: uuids(in.Scan.Skip), limit: in.Scan.Limit, backoff: in.Scan.Backoff})
	if err != nil {
		return nil, err
	}
	out := make([]deploymentgroup.DeploymentGroupID, len(groups))
	for i, g := range groups {
		out[i] = g.ID
	}
	return out, nil
}

// lockDue locks the groups of ids and returns the facts of the ones in q.From on which
// q.Phase has work.
func (s *Store) lockDue(ctx context.Context, tx pgx.Tx, q deployment.GroupQuery, ids []deploymentgroup.DeploymentGroupID) ([]deployment.GroupFact, error) {
	locked, err := s.q.LockGroups(ctx, tx, uuids(ids))
	if err != nil {
		return nil, fmt.Errorf("lock the deployment groups: %w", err)
	}
	if len(locked) == 0 {
		return nil, nil
	}
	// A later statement reads what the writers that held the lock left.
	groups, err := s.facts(ctx, tx, scan{state: q.From, phase: q.Phase, ids: uuids(locked), limit: len(locked)})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(groups, func(g deployment.GroupFact) bool { return !g.Due(q.Phase) }), nil
}

// MoveGroups moves the groups of ids that are in q.From and meet the condition of q.Phase to
// to, records the change and returns the moved ids. A move to failed marks the late
// components failed, a move to ready records its components as ready and a move to
// terminated marks them terminated.
func (s *Store) MoveGroups(ctx context.Context, q deployment.GroupQuery, to deployment.DeploymentGroupState, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	var done []deploymentgroup.DeploymentGroupID
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		groups, err := s.lockDue(ctx, tx, q, ids)
		if err != nil {
			return err
		}
		done = nil
		if len(groups) == 0 {
			return nil
		}
		if done, err = s.move(ctx, tx, groupMove{q: q, to: to}, groups); err != nil {
			return fmt.Errorf("%s of the deployment groups: %w", q.Phase, err)
		}
		return nil
	})
	// The new state has Actions of its own.
	if err == nil && len(done) > 0 {
		s.deps.Wake.Notify(deploymentgroup.Kind{}.Type())
	}
	return done, err
}

// groupMove is the move of the phase of q to the state to.
type groupMove struct {
	q  deployment.GroupQuery
	to deployment.DeploymentGroupState
}

// move sets the components of groups as the phase leaves them, moves the groups and returns
// their ids.
func (s *Store) move(ctx context.Context, tx pgx.Tx, m groupMove, groups []deployment.GroupFact) ([]deploymentgroup.DeploymentGroupID, error) {
	done := make([]deploymentgroup.DeploymentGroupID, 0, len(groups))
	changes := make([]history.StateChange, 0, len(groups))
	var components []deployment.ComponentFact
	for _, g := range groups {
		change := history.StateChange{Target: g.ID.Runtime(), From: lifecycle.State(m.q.From), To: lifecycle.State(m.to)}
		switch phase := m.q.Phase; phase {
		case deployment.PhaseFailGroupCreating:
			late := g.Targets(phase)
			change.Result, change.Phase, change.ErrorCode = history.ResultFailure, phase, "dependency_timeout"
			change.Message = fmt.Sprintf("the component %q was not ready within the dependency timeout", late[0].Name)
			components = append(components, late...)
		case deployment.PhaseFinishGroupCreating, deployment.PhaseFinishTerminating:
			components = append(components, g.Components...)
		}
		done = append(done, g.ID)
		changes = append(changes, change)
	}
	var err error
	switch m.q.Phase {
	case deployment.PhaseFailGroupCreating:
		err = s.setComponents(ctx, tx, components, deployment.ComponentFailed)
	case deployment.PhaseFinishGroupCreating:
		err = s.q.MarkComponentsReady(ctx, tx, componentIDs(components))
	case deployment.PhaseFinishTerminating:
		err = s.setComponents(ctx, tx, components, deployment.ComponentTerminated)
	}
	if err != nil {
		return nil, err
	}
	if err := s.q.MoveGroups(ctx, tx, sqlgen.MoveGroupsParams{Ids: uuids(done), ToState: string(m.to)}); err != nil {
		return nil, err
	}
	return done, s.history.Record(ctx, tx, history.Changes{States: changes})
}

func (s *Store) setComponents(ctx context.Context, tx pgx.Tx, components []deployment.ComponentFact, state deployment.DeploymentGroupComponentState) error {
	return s.q.SetComponentState(ctx, tx, sqlgen.SetComponentStateParams{Ids: componentIDs(components), State: string(state)})
}

// MarkReady records the ready components of the groups of ids in from.
func (s *Store) MarkReady(ctx context.Context, from deployment.DeploymentGroupState, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	return s.act(ctx, deployment.GroupQuery{Phase: deployment.PhaseMarkReady, From: from}, ids)
}

// FailComponents marks failed the late components of the ready groups of ids.
func (s *Store) FailComponents(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	return s.act(ctx, deployment.GroupQuery{Phase: deployment.PhaseFailComponents, From: deployment.DeploymentGroupReady}, ids)
}

// EndComponents requests the termination of the deployments of the components of the groups
// of ids in from that are due, and deletes a removed component whose deployment ended, with
// its access tokens.
func (s *Store) EndComponents(ctx context.Context, from deployment.DeploymentGroupState, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	done, err := s.act(ctx, deployment.GroupQuery{Phase: deployment.PhaseEndComponents, From: from}, ids)
	if err == nil && len(done) > 0 {
		s.deps.Wake.Notify(deployment.Type())
	}
	return done, err
}

// act applies the Action of q to the groups of ids it has work on, in one transaction, and
// returns those ids.
func (s *Store) act(ctx context.Context, q deployment.GroupQuery, ids []deploymentgroup.DeploymentGroupID) ([]deploymentgroup.DeploymentGroupID, error) {
	var done []deploymentgroup.DeploymentGroupID
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		groups, err := s.lockDue(ctx, tx, q, ids)
		if err != nil {
			return err
		}
		done = nil
		if len(groups) == 0 {
			return nil
		}
		var targets []deployment.ComponentFact
		for _, g := range groups {
			done = append(done, g.ID)
			targets = append(targets, g.Targets(q.Phase)...)
		}
		switch q.Phase {
		case deployment.PhaseMarkReady:
			err = s.q.MarkComponentsReady(ctx, tx, componentIDs(targets))
		case deployment.PhaseFailComponents:
			err = s.setComponents(ctx, tx, targets, deployment.ComponentFailed)
		default:
			err = s.end(ctx, tx, targets)
		}
		if err == nil {
			err = s.complete(ctx, tx, q, done)
		}
		if err != nil {
			return fmt.Errorf("%s of the deployment groups: %w", q.Phase, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return done, nil
}

// end requests the termination of the live deployments of components and deletes the others. A termination is requested one deployment at a time: the history of
// a desired state is written row by row.
func (s *Store) end(ctx context.Context, tx pgx.Tx, components []deployment.ComponentFact) error {
	var removed []deployment.ComponentFact
	for _, c := range components {
		if !c.Live {
			removed = append(removed, c)
			continue
		}
		if err := s.deps.Deployments.Terminate(ctx, tx, c.DeploymentID); err != nil {
			return err
		}
	}
	if len(removed) == 0 {
		return nil
	}
	if err := s.q.DeleteDependencyTokens(ctx, tx, componentIDs(removed)); err != nil {
		return fmt.Errorf("delete the access tokens of the dependencies: %w", err)
	}
	if err := s.q.DeleteComponents(ctx, tx, componentIDs(removed)); err != nil {
		return fmt.Errorf("delete the components: %w", err)
	}
	return nil
}

// CreateComponents makes the deployments of the components of the groups of ids in from whose
// dependencies are ready, each in its own transaction under the lock of the group. A component
// that is refused or ends in an error writes a failure row of the group, with the code of
// which it was, and does not stop the others. It returns an error only when it committed
// nothing.
func (s *Store) CreateComponents(ctx context.Context, from deployment.DeploymentGroupState, ids []deploymentgroup.DeploymentGroupID) (deployment.ComponentsCreated, error) {
	var out deployment.ComponentsCreated
	q := deployment.GroupQuery{Phase: deployment.PhaseCreateComponents, From: from}
	groups, err := s.facts(ctx, s.deps.Pool, scan{state: from, phase: q.Phase, ids: uuids(ids), limit: len(ids)})
	if err != nil {
		return out, err
	}
	var errs []error
	woke := false
	for _, g := range groups {
		var reasons []string
		code, made := deployment.CodeComponentError, false
		for _, c := range g.Targets(q.Phase) {
			reason, done, err := s.createComponent(ctx, q, g.ID, c.ID)
			switch {
			case err != nil:
				errs = append(errs, fmt.Errorf("make the component %q of the deployment group %s: %w", c.Name, g.ID, err))
				reasons = append(reasons, c.Name+": its deployment could not be made")
			case reason != "":
				code = deployment.CodeComponentRejected
				reasons = append(reasons, c.Name+": "+reason)
			case done:
				made = true
			}
		}
		woke = woke || made
		switch {
		case len(reasons) > 0:
			err := s.recordFailure(ctx, history.Failure{Target: g.ID.Runtime(), State: lifecycle.State(from),
				Phase: q.Phase, ErrorCode: code, Message: fmt.Sprint(reasons)})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			out.Failed = append(out.Failed, g.ID)
		case made:
			if err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error { return s.complete(ctx, tx, q, []deploymentgroup.DeploymentGroupID{g.ID}) }); err != nil {
				errs = append(errs, err)
			}
			out.Done = append(out.Done, g.ID)
		}
	}
	if woke {
		s.deps.Wake.Notify(deployment.Type())
	}
	// An error after a commit would make the loop apply the other groups again.
	if len(out.Done)+len(out.Failed) == 0 {
		return out, errors.Join(errs...)
	}
	if len(errs) > 0 {
		slog.ErrorContext(ctx, "components not made", "error", errors.Join(errs...))
	}
	return out, nil
}

// complete writes the completion rows of the phase of q for the groups of ids whose last row
// of it is a failure, so the next failure counts from 1.
func (s *Store) complete(ctx context.Context, tx pgx.Tx, q deployment.GroupQuery, ids []deploymentgroup.DeploymentGroupID) error {
	failed, err := s.q.FailedPhases(ctx, tx, sqlgen.FailedPhasesParams{Ids: uuids(ids), State: string(q.From), Phase: q.Phase})
	if err != nil {
		return fmt.Errorf("read the last rows of %s: %w", q.Phase, err)
	}
	state := lifecycle.State(q.From)
	changes := make([]history.StateChange, len(failed))
	for i, id := range failed {
		target := entity.NewID[deploymentgroup.Kind](id).Runtime()
		changes[i] = history.StateChange{Target: target, From: state, To: state, Phase: q.Phase}
	}
	return s.history.Record(ctx, tx, history.Changes{States: changes})
}

func (s *Store) recordFailure(ctx context.Context, f history.Failure) error {
	return pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		return s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{f}})
	})
}

// createComponent makes one component when it is still due under the lock of its group. It
// returns the reason of a refusal, and whether it made the component.
func (s *Store) createComponent(ctx context.Context, q deployment.GroupQuery, group deploymentgroup.DeploymentGroupID, component uuid.UUID) (string, bool, error) {
	var reason string
	made := false
	// The component is left as it is when a dependency has no address to issue its token on: the
	// deployment made is rolled back.
	noAddress := errors.New("a dependency has no address")
	waiting := false
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		groups, err := s.lockDue(ctx, tx, q, []deploymentgroup.DeploymentGroupID{group})
		if err != nil || len(groups) == 0 {
			return err
		}
		targets := groups[0].Targets(q.Phase)
		i := slices.IndexFunc(targets, func(c deployment.ComponentFact) bool { return c.ID == component })
		if i < 0 {
			return nil
		}
		c := targets[i]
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
		issued, err := s.issueTokens(ctx, tx, c.ID)
		if err != nil {
			return err
		}
		if !issued {
			waiting = true
			return noAddress
		}
		made = true
		return s.setComponents(ctx, tx, []deployment.ComponentFact{c}, deployment.ComponentCreated)
	})
	if waiting {
		return "", false, nil
	}
	return reason, made && err == nil, err
}

// issueTokens makes one access token for each dependency of the component, on the ingress of
// the public address of the deployment it depends on, and keeps it encrypted in the dependency.
// The token is "<row id>.<secret>" and only the SHA-256 of the secret is with the token row, as
// the API makes them. It is false, with no token made, when one of them has no such ingress.
func (s *Store) issueTokens(ctx context.Context, tx pgx.Tx, component uuid.UUID) (bool, error) {
	dependencies, err := s.q.ComponentDependencies(ctx, tx, component)
	if err != nil {
		return false, fmt.Errorf("read the dependencies: %w", err)
	}
	if len(dependencies) == 0 {
		return true, nil
	}
	ingresses, ok, err := s.tokenIngresses(ctx, tx, dependencies)
	if err != nil || !ok {
		return false, err
	}
	for _, d := range dependencies {
		if err := s.issueToken(ctx, tx, d.ID, ingresses[d.DeploymentID.UUID()]); err != nil {
			return false, err
		}
	}
	return true, nil
}

// tokenIngresses locks the deployments depended on and then their ingresses, the order a release
// of a deployment locks them in, and returns the ingress of each deployment. It is false when a
// deployment has no public URL or the deletion of its ingress is wanted.
func (s *Store) tokenIngresses(ctx context.Context, tx pgx.Tx, dependencies []sqlgen.ComponentDependenciesRow) (map[uuid.UUID]ingress.IngressID, bool, error) {
	targets := make([]uuid.UUID, len(dependencies))
	for i, d := range dependencies {
		targets[i] = d.DeploymentID.UUID()
	}
	if err := s.q.LockTokenTargets(ctx, tx, targets); err != nil {
		return nil, false, fmt.Errorf("lock the deployments depended on: %w", err)
	}
	frontends, err := s.addresses.Frontends(ctx, tx, targets)
	if err != nil {
		return nil, false, fmt.Errorf("read the addresses of the dependencies: %w", err)
	}
	out := map[uuid.UUID]ingress.IngressID{}
	wanted := map[uuid.UUID]bool{}
	for _, target := range targets {
		first, ok := ingressfrontend.PublicFrontendOf(publications(frontends[target]))
		if !ok || first.URL == nil || *first.URL == "" {
			return nil, false, nil
		}
		i := slices.IndexFunc(frontends[target], func(f ingressaddress.Frontend) bool { return f.ID == first.ID.UUID() })
		id := frontends[target][i].IngressID
		out[target], wanted[id] = entity.NewID[ingress.Kind](id), true
	}
	locked, err := s.q.LockTokenIngresses(ctx, tx, slices.Collect(maps.Keys(wanted)))
	if err != nil {
		return nil, false, fmt.Errorf("lock the ingresses of the dependencies: %w", err)
	}
	return out, len(locked) == len(wanted), nil
}

func (s *Store) issueToken(ctx context.Context, tx pgx.Tx, dependency uuid.UUID, on ingress.IngressID) error {
	secret, err := ingressfrontend.NewTokenSecret()
	if err != nil {
		return fmt.Errorf("make an access token: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("make an access token id: %w", err)
	}
	token := entity.NewFieldID[ingressentity.AccessTokenKind](id)
	stored, err := s.token.EncryptFor(ctx, dependency, string(ingressfrontend.NewToken(token, secret)))
	if err != nil {
		return fmt.Errorf("encrypt an access token: %w", err)
	}
	err = s.q.InsertGroupAccessToken(ctx, tx, sqlgen.InsertGroupAccessTokenParams{ID: token, IngressID: on, TokenHash: secret.Hash})
	if err != nil {
		return fmt.Errorf("write an access token: %w", err)
	}
	err = s.q.SetDependencyToken(ctx, tx, sqlgen.SetDependencyTokenParams{
		ID: dependency, AccessTokenID: &token, Token: pgtype.Text{String: stored, Valid: true}})
	if err != nil {
		return fmt.Errorf("keep an access token: %w", err)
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
