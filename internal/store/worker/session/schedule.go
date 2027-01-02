package workersession

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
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
type noRoom struct {
	// cause is why, nil when the session waits with no reason to record.
	cause *waitCause
}

func (noRoom) Error() string { return "the session waits for a limit or for room on an agent" }

// schedule places the sessions: the pending ones in the order of the tier, then the creation
// time, one after another, since each placement changes the free quantity the next reads. A
// session that goes past a limit of its policies, or that no agent of its resource group has
// room for, waits and only its wait reason is written. The sessions that are placed move to preparing,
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
// placed. The wait reason of a session that waits is written after the rollback.
func (a *applying) place(ctx context.Context, row sqlgen.LockSessionsRow) (bool, error) {
	var moved []uuid.UUID
	p := placing{q: a.s.q, usage: a.s.usage, devices: a.s.devices, agentPage: a.s.agentPage, row: row, to: a.t.To, from: a.t.From, desired: a.t.Desired}
	err := pgx.BeginFunc(ctx, a.tx, func(sub pgx.Tx) error {
		inner := p
		inner.tx = sub
		got, err := inner.run(ctx)
		if err != nil {
			return err
		}
		if !got.placed {
			return noRoom{cause: got.cause}
		}
		moved = got.kernels
		return nil
	})
	switch e := err.(type) {
	case nil:
	case noRoom:
		if e.cause == nil {
			return false, nil
		}
		if err := a.recordWait(ctx, p, *e.cause); err != nil {
			return false, fmt.Errorf("place the session %s: %w", row.ID, err)
		}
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

// recordWait writes the wait reason of the session of p in a savepoint of its own. A failure
// rolls back that savepoint alone and is logged, so the sessions already placed stay placed; a
// canceled context is returned.
func (a *applying) recordWait(ctx context.Context, p placing, c waitCause) error {
	err := pgx.BeginFunc(ctx, a.tx, func(sub pgx.Tx) error {
		p.tx = sub
		return p.recordPlacementWait(ctx, c)
	})
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("record the wait reason: %w", ctx.Err())
	}
	slog.WarnContext(ctx, "the wait reason of a session is not recorded", "session_id", p.row.ID, "error", err)
	return nil
}

// placing places the kernels of one session in the transaction of its savepoint.
type placing struct {
	q       *sqlgen.Queries
	usage   *replicausage.Reader
	devices *devicecount.Store
	// agentPage is Options.AgentPage.
	agentPage int
	// gpu is the GPU each kernel of the session asks for.
	gpu     map[uuid.UUID]gpufit.Request
	tx      pgx.Tx
	row     sqlgen.LockSessionsRow
	from    session.State
	desired session.DesiredState
	to      session.State
}

// placement is what placing.run did.
type placement struct {
	kernels []uuid.UUID
	placed  bool
	// cause is why the session waits, nil when it was placed or has no reason to record.
	cause *waitCause
}

// run finds the agents, checks the limits, reserves and assigns. The limits are checked after
// the agents are found, since the quantity of whole devices is the memory of the chosen devices. It returns the kernels it
// assigned, or nothing written and the cause when the session waits.
func (p placing) run(ctx context.Context) (placement, error) {
	ks, err := p.q.SessionKernels(ctx, p.tx, []uuid.UUID{p.row.ID.UUID()})
	if err != nil {
		return placement{}, fmt.Errorf("read the kernels: %w", err)
	}
	var kernels []uuid.UUID
	for _, k := range ks {
		if session.KernelState(k.State) == session.KernelPending {
			kernels = append(kernels, k.ID)
		}
	}
	if len(kernels) == 0 {
		return placement{}, nil
	}
	if p.gpu, err = p.gpuRequests(ctx, kernels); err != nil {
		return placement{}, err
	}
	agents, ok, err := p.agents(ctx, kernels)
	if err != nil {
		return placement{}, err
	}
	if !ok {
		return placement{cause: &waitCause{kind: session.WaitNoAgent}}, nil
	}
	over, err := p.overLimit(ctx, kernels)
	if err != nil || over != nil {
		return placement{cause: over}, err
	}
	if p.row.ClusterMode == string(session.SingleNode) {
		reserved, err := p.reserve(ctx, kernels, agents)
		if err != nil {
			return placement{}, err
		}
		if !reserved {
			return placement{cause: &waitCause{kind: session.WaitNoAgent}}, nil
		}
	}
	assigned, err := p.q.AssignKernels(ctx, p.tx, sqlgen.AssignKernelsParams{KernelIds: kernels, AgentIds: agents})
	if err != nil {
		return placement{}, fmt.Errorf("assign the kernels: %w", err)
	}
	if len(assigned) != len(kernels) {
		return placement{}, fmt.Errorf("assigned %d of %d kernels", len(assigned), len(kernels))
	}
	moved, err := p.q.MoveSessions(ctx, p.tx, sqlgen.MoveSessionsParams{
		ToState: string(p.to), Ids: []uuid.UUID{p.row.ID.UUID()}, FromState: string(p.from), DesiredState: string(p.desired),
	})
	if err != nil {
		return placement{}, fmt.Errorf("move the session: %w", err)
	}
	if len(moved) != 1 {
		return placement{}, nil
	}
	if err := p.q.DeleteWaitReasons(ctx, p.tx, []uuid.UUID{p.row.ID.UUID()}); err != nil {
		return placement{}, fmt.Errorf("delete the wait reason: %w", err)
	}
	return placement{kernels: assigned, placed: true}, nil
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

// findAgent picks an agent, locks it before anything is reserved on it and records the GPU of the
// kernels. It reports false when no agent has room, or when the picked one left the resource group,
// stopped being schedulable or got a node label value the group does not select since it was
// picked: the session waits and the next cycle picks again. The devices of an agent are read again
// under its lock, which a node report takes before it changes them, and an agent that no longer
// meets the requests is passed over. The agents of a multi-node session are locked in the order of
// its kernels.
func (p placing) findAgent(ctx context.Context, kernels []uuid.UUID, strict bool) (uuid.UUID, bool, error) {
	reqs := make([]gpufit.Request, len(kernels))
	for i, k := range kernels {
		reqs[i] = p.gpu[k]
	}
	gpu := slices.ContainsFunc(reqs, asksGPU)
	found, err := p.q.FindAgents(ctx, p.tx, sqlgen.FindAgentsParams{
		ResourceGroupID: p.row.ResourceGroupID, Strict: strict, SessionID: p.row.ID, KernelIds: kernels,
		// Without a GPU the first agent is the one.
		MaxAgents: pgtype.Int4{Int32: 1, Valid: !gpu},
	})
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("find an agent: %w", err)
	}
	for len(found) > 0 {
		at := 0
		if gpu {
			picked, ok, err := p.fit(ctx, found, reqs)
			if err != nil || !ok {
				return uuid.Nil, false, err
			}
			at = slices.IndexFunc(found, func(f sqlgen.FindAgentsRow) bool { return f.ID == picked.agent })
		}
		id := found[at].ID
		// A statement of its own: it reads what was committed after FindAgents.
		agent, ok, err := db.Optional(p.q.LockAgent(ctx, p.tx, id))
		if err != nil {
			return uuid.Nil, false, fmt.Errorf("lock the agent %s: %w", id, err)
		}
		if !ok || agent.ResourceGroupID != p.row.ResourceGroupID || !agent.Schedulable || !agent.Selected {
			return uuid.Nil, false, nil
		}
		if !gpu {
			return id.UUID(), true, nil
		}
		picked, ok, err := p.fit(ctx, found[at:at+1], reqs)
		if err != nil {
			return uuid.Nil, false, err
		}
		if ok {
			return id.UUID(), true, p.record(ctx, kernels, id.UUID(), picked.choices)
		}
		found = slices.Delete(found, at, at+1)
	}
	return uuid.Nil, false, nil
}

// pick is the agent of some kernels and the group chosen for each of them.
type pick struct {
	agent   entity.AgentID
	choices []gpufit.Choice
	// left is the devices of the agent after the choices, and takes their cuda.mem.
	left  gpufit.Node
	takes *big.Rat
}

// fit returns the first of the agents whose devices meet the requests and whose free cuda.mem
// covers what they take, with the group chosen for each request. It reads the devices in the pages of
// agentPages and stops at the page that holds such an agent.
func (p placing) fit(ctx context.Context, found []sqlgen.FindAgentsRow, reqs []gpufit.Request) (pick, bool, error) {
	for page := range agentPages(found, p.agentPage) {
		ids := make([]entity.AgentID, len(page))
		for i, f := range page {
			ids[i] = f.ID
		}
		agents, err := p.devices.Agents(ctx, p.tx, ids)
		if err != nil {
			return pick{}, false, fmt.Errorf("read the devices of the agents: %w", err)
		}
		nodes := make(map[entity.AgentID]gpufit.Node, len(agents))
		for _, a := range agents {
			nodes[a.ID] = node(a)
		}
		picked, ok, err := fitNodes(page, fitState{nodes: nodes}, reqs)
		if err != nil || ok {
			return picked, ok, err
		}
	}
	return pick{}, false, nil
}

// fitState is the devices of the agents and the cuda.mem earlier kernels of the same session
// take of each, which nothing has reserved yet.
type fitState struct {
	nodes map[entity.AgentID]gpufit.Node
	taken map[entity.AgentID]*big.Rat
}

// fitNodes is the rule of the placement over the agents of FindAgents: the first whose devices
// meet the requests and whose free cuda.mem covers them.
func fitNodes(found []sqlgen.FindAgentsRow, state fitState, reqs []gpufit.Request) (pick, bool, error) {
	for _, f := range found {
		placed, ok := gpufit.Place(state.nodes[f.ID], reqs)
		if !ok {
			continue
		}
		free, ok := new(big.Rat).SetString(f.FreeCudaMemory)
		if !ok {
			return pick{}, false, fmt.Errorf("the free cuda.mem %q is not a decimal number", f.FreeCudaMemory)
		}
		if t := state.taken[f.ID]; t != nil {
			free.Sub(free, t)
		}
		if placed.Within(free) {
			return pick{agent: f.ID, choices: placed.Choices, left: placed.Left, takes: placed.Memory}, true, nil
		}
	}
	return pick{}, false, nil
}

// record records the agent and the chosen GPU of the kernels that ask for one.
func (p placing) record(ctx context.Context, kernels []uuid.UUID, agent uuid.UUID, choices []gpufit.Choice) error {
	params := sqlgen.PlaceKernelsParams{}
	for i, c := range choices {
		if c.Memory == nil {
			continue
		}
		model := uuid.Nil
		if c.Model != nil {
			model = c.Model.UUID()
		}
		params.KernelIds = append(params.KernelIds, kernels[i])
		params.AgentIds = append(params.AgentIds, agent)
		params.DeviceModelIds = append(params.DeviceModelIds, model)
		params.DeviceMemories = append(params.DeviceMemories, c.Memory.FloatString(0))
	}
	if len(params.KernelIds) == 0 {
		return nil
	}
	n, err := p.q.PlaceKernels(ctx, p.tx, params)
	if err != nil {
		return fmt.Errorf("record the devices of the kernels: %w", err)
	}
	if n != int64(len(params.KernelIds)) {
		return fmt.Errorf("recorded the devices of %d of %d kernels", n, len(params.KernelIds))
	}
	return nil
}

// gpuRequests reads the GPU each kernel asks for.
func (p placing) gpuRequests(ctx context.Context, kernels []uuid.UUID) (map[uuid.UUID]gpufit.Request, error) {
	rows, err := p.q.KernelGPURequests(ctx, p.tx, kernels)
	if err != nil {
		return nil, fmt.Errorf("read the GPU requests of the kernels: %w", err)
	}
	out := make(map[uuid.UUID]gpufit.Request, len(rows))
	for _, r := range rows {
		req, err := gpuRequest(r)
		if err != nil {
			return nil, err
		}
		out[r.ID] = req
	}
	return out, nil
}

// gpuRequest is the GPU one kernel asks for. The cuda.mem of a request of whole devices is not
// read: the copied request of a restart holds what the old devices settled.
func gpuRequest(r sqlgen.KernelGPURequestsRow) (gpufit.Request, error) {
	out := gpufit.Request{Model: gpufit.ModelID(r.ModelID), Devices: r.CudaDevices, Memory: new(big.Rat)}
	if out.Devices == 0 {
		if _, ok := out.Memory.SetString(r.CudaMemory); !ok {
			return gpufit.Request{}, fmt.Errorf("the cuda.mem %q is not a decimal number", r.CudaMemory)
		}
	}
	return out, nil
}

// node counts the groups of an agent.
func node(a devicecount.Agent) gpufit.Node {
	devices := make([]gpufit.Device, len(a.Devices))
	for i, d := range a.Devices {
		devices[i] = gpufit.Device(d)
	}
	holds := make([]gpufit.Hold, len(a.Holds))
	for i, h := range a.Holds {
		holds[i] = gpufit.Hold(h)
	}
	return gpufit.NewNode(a.ID, devices, holds)
}

func asksGPU(r gpufit.Request) bool {
	return r.Devices > 0 || (r.Memory != nil && r.Memory.Sign() > 0)
}

// overLimit returns the first limit the session, with the sessions that hold resources, goes
// past, nil when it stays within every resource policy that applies to it: the policy of its user,
// its project and its domain, for every resource group together and for its resource group.
func (p placing) overLimit(ctx context.Context, kernels []uuid.UUID) (*waitCause, error) {
	policies, err := p.q.ApplicablePolicies(ctx, p.tx, sqlgen.ApplicablePoliciesParams{
		UserID: nullUUID(p.row.UserID), ResourceGroupID: p.row.ResourceGroupID, ProjectID: p.row.ProjectID,
	})
	if err != nil {
		return nil, fmt.Errorf("read the resource policies: %w", err)
	}
	own, err := p.ownReplicaGroup(ctx)
	if err != nil {
		return nil, err
	}
	for _, pol := range policies {
		rg := uuid.NullUUID{}
		if pol.PerGroup {
			rg = uuid.NullUUID{UUID: p.row.ResourceGroupID.UUID(), Valid: true}
		}
		var ofGroup *entity.ResourceGroupID
		if pol.PerGroup {
			ofGroup = &p.row.ResourceGroupID
		}
		filter, err := scopeFilter(pol.Scope, pol.ScopeID.UUID(), ofGroup)
		if err != nil {
			return nil, err
		}
		// The session takes one place its own replica group holds for it.
		filter.Placing = own
		replicas, err := p.usage.Total(ctx, p.tx, filter)
		if err != nil {
			return nil, err
		}
		got, err := exceeds(ctx, p.q, p.tx, limitCheck{policy: pol, group: rg, kernels: kernels, replicas: replicas.Replicas, replicaSlots: replicas.Slots})
		if err != nil {
			return nil, err
		}
		if got.SessionsExceeded {
			return &waitCause{kind: session.WaitSessionLimit}, nil
		}
		if got.SlotName != "" {
			return &waitCause{kind: session.WaitResourceLimit, limit: session.ResourceLimit{
				Scope: pol.Scope, PerGroup: pol.PerGroup, Slot: got.SlotName, Quantity: got.Quantity,
			}}, nil
		}
	}
	return nil, nil
}

// ownReplicaGroup is the replica group of the session of a replica.
func (p placing) ownReplicaGroup(ctx context.Context) (uuid.NullUUID, error) {
	ids, err := p.q.SessionReplicaGroup(ctx, p.tx, p.row.ID)
	if err != nil {
		return uuid.NullUUID{}, fmt.Errorf("read the replica group of the session %s: %w", p.row.ID, err)
	}
	var out uuid.NullUUID
	for _, id := range ids {
		out = uuid.NullUUID{UUID: id, Valid: true}
	}
	return out, nil
}

// limitCheck is one policy to check: the demand of the kernels or of a replica group, and what
// the replicas without a session already hold.
type limitCheck struct {
	policy sqlgen.ApplicablePoliciesRow
	// group is set for a policy of the assignment to a resource group.
	group   uuid.NullUUID
	kernels []uuid.UUID
	demand  []replicausage.Slot
	// replicas and replicaSlots are what is held by replicas.
	replicas     int64
	replicaSlots []replicausage.Slot
}

// exceeds checks one policy.
func exceeds(ctx context.Context, q *sqlgen.Queries, tx pgx.Tx, c limitCheck) (sqlgen.UserExceedsRow, error) {
	holding := holdingStates()
	pol := c.policy
	scope := pol.ScopeID.UUID()
	demandIDs, demandQuantities := quantityArrays(c.demand)
	replicaIDs, replicaQuantities := quantityArrays(c.replicaSlots)
	var out sqlgen.UserExceedsRow
	var err error
	switch pol.Scope {
	case scopeUser:
		id := entity.NewID[entity.UserKind](scope)
		out, err = q.UserExceeds(ctx, tx, sqlgen.UserExceedsParams{
			ScopeID: &id, ResourceGroupID: c.group, Holding: holding, KernelIds: c.kernels, PolicyID: pol.PolicyID,
			ReplicaCount: c.replicas, ReplicaSlotIds: replicaIDs, ReplicaQuantities: replicaQuantities,
			DemandSlotIds: demandIDs, DemandQuantities: demandQuantities,
		})
	case scopeProject:
		var row sqlgen.ProjectExceedsRow
		row, err = q.ProjectExceeds(ctx, tx, sqlgen.ProjectExceedsParams{
			ScopeID: entity.NewID[entity.ProjectKind](scope), ResourceGroupID: c.group, Holding: holding, KernelIds: c.kernels, PolicyID: pol.PolicyID,
			ReplicaCount: c.replicas, ReplicaSlotIds: replicaIDs, ReplicaQuantities: replicaQuantities,
			DemandSlotIds: demandIDs, DemandQuantities: demandQuantities,
		})
		out = sqlgen.UserExceedsRow(row)
	case scopeDomain:
		var row sqlgen.DomainExceedsRow
		row, err = q.DomainExceeds(ctx, tx, sqlgen.DomainExceedsParams{
			ScopeID: entity.NewID[entity.DomainKind](scope), ResourceGroupID: c.group, Holding: holding, KernelIds: c.kernels, PolicyID: pol.PolicyID,
			ReplicaCount: c.replicas, ReplicaSlotIds: replicaIDs, ReplicaQuantities: replicaQuantities,
			DemandSlotIds: demandIDs, DemandQuantities: demandQuantities,
		})
		out = sqlgen.UserExceedsRow(row)
	default:
		return sqlgen.UserExceedsRow{}, fmt.Errorf("unknown scope %q of a resource policy", pol.Scope)
	}
	if err != nil {
		return sqlgen.UserExceedsRow{}, fmt.Errorf("check the %s resource policy %s: %w", pol.Scope, pol.PolicyID, err)
	}
	return out, nil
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
