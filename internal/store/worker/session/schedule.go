package workersession

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// The scopes of ApplicablePolicies.
const (
	scopeUser    = "user"
	scopeProject = "project"
	scopeDomain  = "domain"
)

// scheduleLockName is the name the key of the advisory lock that serializes the placements is
// hashed from.
const scheduleLockName = "session_schedule"

// noRoom ends the transaction of one session's placement without a change: the session waits.
type noRoom struct{}

func (noRoom) Error() string { return "the session waits for a limit or for room on an agent" }

// schedule places the sessions: the pending ones in the order of the tier, then the creation
// time, one after another, since each placement changes the free quantity the next reads. A
// session that goes past a limit of its policies, or that no agent of its resource group has
// room for, waits and nothing is written for it. The sessions that are placed move to preparing,
// with their kernels, which have an agent and their quantity reserved on it.
func (a *applying) schedule(ctx context.Context, rows []sqlgen.LockSessionsRow) (session.Outcome, error) {
	slices.SortFunc(rows, func(l, r sqlgen.LockSessionsRow) int {
		return cmp.Or(
			cmp.Compare(r.Tier, l.Tier),
			l.CreatedAt.Time.Compare(r.CreatedAt.Time),
			cmp.Compare(l.ID.String(), r.ID.String()),
		)
	})
	var out session.Outcome
	for _, r := range rows {
		ok, err := a.place(ctx, r)
		if err != nil {
			return session.Outcome{}, err
		}
		if ok {
			out.Moved = append(out.Moved, r.ID)
		} else {
			out.Waiting = append(out.Waiting, r.ID)
		}
	}
	return out, nil
}

// place reserves the quantity of the kernels of the session on the agents, gives them to the
// kernels and moves the session, in a savepoint that is rolled back when the session waits, so
// the next session counts this one against the limits. It reports whether the session was
// placed.
func (a *applying) place(ctx context.Context, row sqlgen.LockSessionsRow) (bool, error) {
	var moved []uuid.UUID
	err := pgx.BeginFunc(ctx, a.tx, func(sub pgx.Tx) error {
		p := placing{q: a.s.q, tx: sub, row: row, to: a.t.To, from: a.t.From, desired: a.t.Desired}
		var ok bool
		var err error
		moved, ok, err = p.run(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return noRoom{}
		}
		return nil
	})
	switch err.(type) {
	case nil:
	case noRoom:
		return false, nil
	default:
		return false, fmt.Errorf("place the session %s: %w", row.ID, err)
	}
	for _, id := range moved {
		a.changes.States = append(a.changes.States, history.StateChange{
			Target: kernelTarget(id), From: lifecycle.State(session.KernelPending), To: lifecycle.State(session.KernelPreparing),
		})
	}
	a.changes.States = append(a.changes.States, a.sessionChange(row.ID))
	a.kernels = a.kernels || len(moved) > 0
	return true, nil
}

// assignment is the kernels of a session and the agent of each, in order.
type assignment struct{ kernels, agents []uuid.UUID }

// placing places the kernels of one session in the transaction of its savepoint.
type placing struct {
	q       *sqlgen.Queries
	tx      pgx.Tx
	row     sqlgen.LockSessionsRow
	from    session.State
	desired session.DesiredState
	to      session.State
}

// run finds the agents, checks the limits, reserves and assigns. The limits are checked after
// the agents are found, since the quantity of whole devices is the device memory of the agent. It returns the kernels it
// assigned, and false with nothing written when the session waits.
func (p placing) run(ctx context.Context) ([]uuid.UUID, bool, error) {
	ks, err := p.q.SessionKernels(ctx, p.tx, []uuid.UUID{p.row.ID.UUID()})
	if err != nil {
		return nil, false, fmt.Errorf("read the kernels: %w", err)
	}
	var kernels []uuid.UUID
	for _, k := range ks {
		if session.KernelState(k.State) == session.KernelPending {
			kernels = append(kernels, k.ID)
		}
	}
	if len(kernels) == 0 {
		return nil, false, nil
	}
	agents, ok, err := p.agents(ctx, kernels)
	if err != nil || !ok {
		return nil, false, err
	}
	within, err := p.withinLimits(ctx, kernels, agents)
	if err != nil || !within {
		return nil, false, err
	}
	if p.row.ClusterMode == string(session.SingleNode) {
		reserved, err := p.reserve(ctx, kernels, agents)
		if err != nil || !reserved {
			return nil, false, err
		}
	}
	assigned, err := p.q.AssignKernels(ctx, p.tx, sqlgen.AssignKernelsParams{KernelIds: kernels, AgentIds: agents})
	if err != nil {
		return nil, false, fmt.Errorf("assign the kernels: %w", err)
	}
	if len(assigned) != len(kernels) {
		return nil, false, fmt.Errorf("assigned %d of %d kernels", len(assigned), len(kernels))
	}
	moved, err := p.q.MoveSessions(ctx, p.tx, sqlgen.MoveSessionsParams{
		ToState: string(p.to), Ids: []uuid.UUID{p.row.ID.UUID()}, FromState: string(p.from), DesiredState: string(p.desired),
	})
	if err != nil {
		return nil, false, fmt.Errorf("move the session: %w", err)
	}
	if len(moved) != 1 {
		return nil, false, nil
	}
	return assigned, true, nil
}

// reserve reserves the allocations of the kernels on the agents. It reports false when an agent
// has no room left for one of them.
func (p placing) reserve(ctx context.Context, kernels, agents []uuid.UUID) (bool, error) {
	got, err := p.q.ReserveAllocations(ctx, p.tx, sqlgen.ReserveAllocationsParams{KernelIds: kernels, AgentIds: agents})
	if err != nil {
		return false, fmt.Errorf("reserve the allocations: %w", err)
	}
	return got.Reserved == got.Expected, nil
}

// agents returns the agent of each kernel, locked by findAgent. A single-node session has one agent for all of its
// kernels. A multi-node session takes the first agent with room for each kernel, and reserves
// each kernel at once, so the next kernel sees the quantity left.
func (p placing) agents(ctx context.Context, kernels []uuid.UUID) ([]uuid.UUID, bool, error) {
	strict := p.row.AgentSelectionPolicy == string(session.AgentStrict)
	if p.row.ClusterMode == string(session.SingleNode) {
		agent, ok, err := p.findAgent(ctx, kernels, strict)
		if err != nil || !ok {
			return nil, false, err
		}
		out := make([]uuid.UUID, len(kernels))
		for i := range out {
			out[i] = agent
		}
		return out, true, nil
	}
	out := make([]uuid.UUID, 0, len(kernels))
	for _, k := range kernels {
		agent, ok, err := p.findAgent(ctx, []uuid.UUID{k}, strict)
		if err != nil || !ok {
			return nil, false, err
		}
		reserved, err := p.reserve(ctx, []uuid.UUID{k}, []uuid.UUID{agent})
		if err != nil || !reserved {
			return nil, false, err
		}
		out = append(out, agent)
	}
	return out, true, nil
}

// findAgent picks an agent and locks it before anything is reserved on it. It reports false
// when no agent has room, or when the picked one left the resource group, stopped being
// schedulable or got a node label value the group does not select since it was picked: the session waits and the next cycle picks again. The agents of
// a multi-node session are locked in the order of its kernels.
func (p placing) findAgent(ctx context.Context, kernels []uuid.UUID, strict bool) (uuid.UUID, bool, error) {
	id, ok, err := db.Optional(p.q.FindAgent(ctx, p.tx, sqlgen.FindAgentParams{
		ResourceGroupID: p.row.ResourceGroupID, Strict: strict, SessionID: p.row.ID, KernelIds: kernels,
	}))
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("find an agent: %w", err)
	}
	if !ok {
		return uuid.Nil, false, nil
	}
	// A statement of its own: it reads what was committed after FindAgent.
	agent, ok, err := db.Optional(p.q.LockAgent(ctx, p.tx, id))
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("lock the agent %s: %w", id, err)
	}
	if !ok || agent.ResourceGroupID != p.row.ResourceGroupID || !agent.Schedulable || !agent.Selected {
		return uuid.Nil, false, nil
	}
	return id.UUID(), true, nil
}

// withinLimits reports whether the session, with the sessions that hold resources, stays within
// the limits of every resource policy that applies to it: the policy of its user, its project
// and its domain, for every resource group together and for its resource group. agents is the
// agent of each kernel.
func (p placing) withinLimits(ctx context.Context, kernels, agents []uuid.UUID) (bool, error) {
	policies, err := p.q.ApplicablePolicies(ctx, p.tx, sqlgen.ApplicablePoliciesParams{
		UserID: nullUUID(p.row.UserID), ResourceGroupID: p.row.ResourceGroupID, ProjectID: p.row.ProjectID,
	})
	if err != nil {
		return false, fmt.Errorf("read the resource policies: %w", err)
	}
	for _, pol := range policies {
		rg := uuid.NullUUID{}
		if pol.PerGroup {
			rg = uuid.NullUUID{UUID: p.row.ResourceGroupID.UUID(), Valid: true}
		}
		exceeded, err := p.exceeds(ctx, pol, rg, assignment{kernels: kernels, agents: agents})
		if err != nil {
			return false, err
		}
		if exceeded {
			return false, nil
		}
	}
	return true, nil
}

// exceeds checks one policy against the kernels, each with its agent.
func (p placing) exceeds(ctx context.Context, pol sqlgen.ApplicablePoliciesRow, rg uuid.NullUUID, a assignment) (bool, error) {
	holding := holdingStates()
	scope := pol.ScopeID.UUID()
	var exceeded bool
	var err error
	switch pol.Scope {
	case scopeUser:
		id := entity.NewID[entity.UserKind](scope)
		exceeded, err = p.q.UserExceeds(ctx, p.tx, sqlgen.UserExceedsParams{ScopeID: &id, ResourceGroupID: rg, Holding: holding, KernelIds: a.kernels, AgentIds: a.agents, PolicyID: pol.PolicyID})
	case scopeProject:
		exceeded, err = p.q.ProjectExceeds(ctx, p.tx, sqlgen.ProjectExceedsParams{
			ScopeID: entity.NewID[entity.ProjectKind](scope), ResourceGroupID: rg, Holding: holding, KernelIds: a.kernels, AgentIds: a.agents, PolicyID: pol.PolicyID,
		})
	case scopeDomain:
		exceeded, err = p.q.DomainExceeds(ctx, p.tx, sqlgen.DomainExceedsParams{
			ScopeID: entity.NewID[entity.DomainKind](scope), ResourceGroupID: rg, Holding: holding, KernelIds: a.kernels, AgentIds: a.agents, PolicyID: pol.PolicyID,
		})
	default:
		return false, fmt.Errorf("unknown scope %q of a resource policy", pol.Scope)
	}
	if err != nil {
		return false, fmt.Errorf("check the %s resource policy %s: %w", pol.Scope, pol.PolicyID, err)
	}
	return exceeded, nil
}

// holdingStates are the states of a session that counts against the limits of a policy.
func holdingStates() []string {
	states := session.HoldingStates()
	out := make([]string, 0, len(states))
	for _, s := range states {
		out = append(out, string(s))
	}
	return out
}
