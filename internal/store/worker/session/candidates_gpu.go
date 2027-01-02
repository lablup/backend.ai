package workersession

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// maxSchedulePages is the most pages of sessions, each of the limit of the scan, that one scan of
// the sessions to schedule reads.
const maxSchedulePages = 16

// scheduleCursor is a session in the order of the scan: the higher tier, then the earlier creation
// time, then the id.
type scheduleCursor struct {
	tier      int32
	createdAt time.Time
	id        entity.SessionID
}

func cursorOf(r sqlgen.ScheduleCandidatesRow) *scheduleCursor {
	return &scheduleCursor{tier: r.Tier, createdAt: r.CreatedAt.Time, id: r.ID}
}

// before reports whether c comes before o in the scan.
func (c scheduleCursor) before(o scheduleCursor) bool {
	if c.tier != o.tier {
		return c.tier > o.tier
	}
	if !c.createdAt.Equal(o.createdAt) {
		return c.createdAt.Before(o.createdAt)
	}
	return c.id.String() < o.id.String()
}

// scheduleCandidates returns at most sc.Limit sessions to schedule, leaving out those whose GPU
// no agent has room for, as the placement finds it: otherwise they fill the limit every cycle and
// the sessions behind them are not placed. It reads pages until the limit is filled, at most
// maxSchedulePages of them. A scan that stops at that bound goes on from there the next time,
// after the first page, so every session is reached.
//
// At its end it records why the pending sessions it leaves out wait.
//
// It reads with no snapshot: a session that changes its place between two pages is returned once,
// and one wrongly returned waits in the placement, which checks again under the lock of the agent.
func (s *Store) scheduleCandidates(ctx context.Context, t session.Transition, sc session.Scan) ([]entity.SessionID, error) {
	var out, noRoomFor []entity.SessionID
	var next *scheduleCursor
	scan := gpuScan{q: s.q, devices: s.devices, agentPage: s.agentPage, db: s.pool, nodes: map[entity.AgentID]gpufit.Node{}, seen: map[string]bool{}}
	params := scheduleParams(t, sc)
	held, err := readHeldReplicas(ctx, s.usage, s.pool)
	if err != nil {
		return nil, err
	}
	params.ReplicaUserIds, params.ReplicaProjectIds, params.ReplicaGroupIds, params.ReplicaDomainIds = held.users, held.projects, held.groups, held.domains
	saved := s.resume.Load()
	for page := range maxSchedulePages {
		rows, err := s.q.ScheduleCandidates(ctx, s.pool, params)
		if err != nil {
			return nil, err
		}
		fits, err := scan.fits(ctx, rows)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			switch {
			case !fits[r.ID]:
				noRoomFor = append(noRoomFor, r.ID)
			case len(out) < int(params.Lim) && !slices.Contains(out, r.ID):
				out = append(out, r.ID)
			}
		}
		if len(out) >= int(params.Lim) || len(rows) < int(params.Lim) || params.Lim == 0 {
			break
		}
		last := cursorOf(rows[len(rows)-1])
		if page == 0 && saved != nil && last.before(*saved) {
			last = saved
		}
		if page == maxSchedulePages-1 {
			next = last
		}
		id := last.id.UUID()
		params.AfterID, params.AfterTier = uuid.NullUUID{UUID: id, Valid: true}, last.tier
		params.AfterCreatedAt.Time, params.AfterCreatedAt.Valid = last.createdAt, true
	}
	s.resume.Store(next)
	if err := s.recordScanWaits(ctx, scanWaits{noRoom: noRoomFor, limit: sc.Limit, replicas: held}); err != nil {
		return nil, err
	}
	return out, nil
}

// gpuScan is what one scan reads once: the devices of each agent, and whether the kernels of one
// shape fit.
type gpuScan struct {
	q       *sqlgen.Queries
	devices *devicecount.Store
	// agentPage is Options.AgentPage.
	agentPage int
	db        sqlgen.DBTX
	nodes     map[entity.AgentID]gpufit.Node
	seen      map[string]bool
}

// scanKernel is a pending kernel of a session of a page.
type scanKernel struct {
	id    uuid.UUID
	req   gpufit.Request
	shape string
}

// fits reports, for each session of the page, whether the placement finds agents for its GPU. A
// session that asks for no GPU fits.
func (g gpuScan) fits(ctx context.Context, rows []sqlgen.ScheduleCandidatesRow) (map[entity.SessionID]bool, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID.UUID()
	}
	found, err := g.q.ScheduleKernels(ctx, g.db, ids)
	if err != nil {
		return nil, fmt.Errorf("read the kernels of the sessions to schedule: %w", err)
	}
	kernels := map[entity.SessionID][]scanKernel{}
	for _, k := range found {
		req, err := gpuRequest(sqlgen.KernelGPURequestsRow{ID: k.ID, CudaDevices: k.CudaDevices, ModelID: k.ModelID, CudaMemory: k.CudaMemory})
		if err != nil {
			return nil, err
		}
		kernels[k.SessionID] = append(kernels[k.SessionID], scanKernel{id: k.ID, req: req, shape: k.Shape})
	}
	out := make(map[entity.SessionID]bool, len(rows))
	for _, r := range rows {
		list := kernels[r.ID]
		if !slices.ContainsFunc(list, func(k scanKernel) bool { return asksGPU(k.req) }) {
			out[r.ID] = true
			continue
		}
		parts := []string{r.ResourceGroupID.String(), r.ClusterMode, r.AgentSelectionPolicy}
		for _, k := range list {
			model := ""
			if k.req.Model != nil {
				model = k.req.Model.String()
			}
			parts = append(parts, fmt.Sprintf("%s/%d/%s/%s", model, k.req.Devices, k.req.Memory.RatString(), k.shape))
		}
		key := strings.Join(parts, ";")
		ok, known := g.seen[key]
		if !known {
			if ok, err = g.session(ctx, r, list); err != nil {
				return nil, err
			}
			g.seen[key] = ok
		}
		out[r.ID] = ok
	}
	return out, nil
}

// session finds agents for the kernels of one session as the placement does: one agent for all of
// them in a single-node session, else one for each, counting what the earlier ones take.
func (g gpuScan) session(ctx context.Context, row sqlgen.ScheduleCandidatesRow, kernels []scanKernel) (bool, error) {
	groups := [][]scanKernel{kernels}
	if row.ClusterMode != string(session.SingleNode) {
		groups = slices.Collect(slices.Chunk(kernels, 1))
	}
	state := fitState{nodes: map[entity.AgentID]gpufit.Node{}, taken: map[entity.AgentID]*big.Rat{}}
	var placedKernels, placedAgents []uuid.UUID
	for _, group := range groups {
		ids := make([]uuid.UUID, len(group))
		reqs := make([]gpufit.Request, len(group))
		for i, k := range group {
			ids[i], reqs[i] = k.id, k.req
		}
		agents, err := g.q.FindAgents(ctx, g.db, sqlgen.FindAgentsParams{
			ResourceGroupID: row.ResourceGroupID, Strict: row.AgentSelectionPolicy == string(session.AgentStrict),
			SessionID: row.ID, KernelIds: ids, PlacedKernelIds: placedKernels, PlacedAgentIds: placedAgents,
		})
		if err != nil {
			return false, fmt.Errorf("find an agent: %w", err)
		}
		picked, ok, err := g.fit(ctx, agents, state, reqs)
		if err != nil || !ok {
			return false, err
		}
		state.nodes[picked.agent] = picked.left
		if state.taken[picked.agent] == nil {
			state.taken[picked.agent] = new(big.Rat)
		}
		state.taken[picked.agent].Add(state.taken[picked.agent], picked.takes)
		for _, id := range ids {
			placedKernels, placedAgents = append(placedKernels, id), append(placedAgents, picked.agent.UUID())
		}
	}
	return true, nil
}

// fit is placing.fit over the devices this scan reads, with what the earlier kernels of the
// session take.
func (g gpuScan) fit(ctx context.Context, found []sqlgen.FindAgentsRow, state fitState, reqs []gpufit.Request) (pick, bool, error) {
	for page := range agentPages(found, g.agentPage) {
		if err := g.read(ctx, page); err != nil {
			return pick{}, false, err
		}
		for _, a := range page {
			if _, ok := state.nodes[a.ID]; !ok {
				state.nodes[a.ID] = g.nodes[a.ID]
			}
		}
		picked, ok, err := fitNodes(page, state, reqs)
		if err != nil || ok {
			return picked, ok, err
		}
	}
	return pick{}, false, nil
}

// read reads the devices of the agents that are not read yet.
func (g gpuScan) read(ctx context.Context, agents []sqlgen.FindAgentsRow) error {
	var ids []entity.AgentID
	for _, a := range agents {
		if _, ok := g.nodes[a.ID]; !ok {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	read, err := g.devices.Agents(ctx, g.db, ids)
	if err != nil {
		return fmt.Errorf("read the devices of the agents: %w", err)
	}
	for _, a := range read {
		g.nodes[a.ID] = node(a)
	}
	return nil
}
