package agentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// Get returns an agent with its status and resources, read from the primary. A read records no
// audit entry.
func (s *Store) Get(ctx context.Context, id entity.AgentID) (agent.Agent, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each agent of ids. One the acting user cannot read or that does not exist is in
// Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.AgentID) (query.Partial[entity.AgentID, agent.Agent], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: only `schedulable` is written.
func (s *Store) Update(ctx context.Context, id entity.AgentID, in agent.UpdateInput) (agent.Agent, error) {
	return standard.Update(ctx, s.std, s.rows, agent.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each agent of items. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []agent.UpdateItem) (query.Partial[entity.AgentID, agent.Agent], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes an agent that is LOST or TERMINATED, with its runtime object, observations,
// resources, image relations and designations, and returns it as it was. An agent in another
// status, and an agent that kernels or replicas still refer to, is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.AgentID) (agent.Agent, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each agent of ids, each in its own savepoint. An item that fails is in
// Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.AgentID) (query.Partial[entity.AgentID, agent.Agent], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// Move moves an agent to another resource group and moves its owner scope with it in the same
// transaction. It needs the UPDATE of the agent and the CREATE of the agent in the new group.
// An agent with an active kernel, or one that an unfinished session or deployment of another
// resource group designates, is a conflict that names the sessions, unless Force is set: then
// those sessions are set to be terminated and the designations are deleted in the same
// transaction. An agent that runs a replica without a session that has not ended is a conflict
// that names the deployments, forced or not. The policy RESCHEDULE is invalid input. An agent
// with a node label value is a conflict: its group follows the label of its node. A move to a group of another execution
// environment, or of one while the agent has none and the reverse, is a conflict, forced or not.
func (s *Store) Move(ctx context.Context, in agent.MoveInput) (agent.MoveResult, error) {
	if err := in.Validate(); err != nil {
		return agent.MoveResult{}, err
	}
	res, err := pipeline.Write(ctx, s.std.Pipeline, moveWrite{s: s, in: in})
	if err != nil {
		return agent.MoveResult{}, err
	}
	if len(res.TerminatingSessionIDs) > 0 {
		s.std.Wakeup.Notify(entity.SessionKind{}.Type())
	}
	return res, nil
}

// moveWrite is the write of Move.
type moveWrite struct {
	s  *Store
	in agent.MoveInput
}

func (w moveWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: agent.MoveOperation(), ID: w.in.ID.Runtime()}
}

// References is the CREATE of the agent in the new group.
func (w moveWrite) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.ScopeRequirement{Op: agent.MoveInGroupOperation(), Scopes: []entity.RuntimeID{w.in.ResourceGroupID.Runtime()}}}
}

func (w moveWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (agent.MoveResult, error) {
	s, in := w.s, w.in
	// The group is locked before the agent, the order of a node report. A missing group is
	// answered after the checks of the agent.
	cluster, found, err := db.Optional(s.q.LockResourceGroupCluster(ctx, tx, in.ResourceGroupID))
	if err != nil {
		return agent.MoveResult{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	cur, err := s.rows.Lock(ctx, tx, in.ID, errcode.Update)
	if err != nil {
		return agent.MoveResult{}, err
	}
	placed, err := s.q.AgentPlacement(ctx, tx, in.ID)
	if err != nil {
		return agent.MoveResult{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if placed.NodeLabelValue.Valid {
		return agent.MoveResult{}, agent.MoveLabeled(placed.NodeLabelValue.String)
	}
	if cur.ResourceGroupID == in.ResourceGroupID {
		return agent.MoveResult{Agent: cur, ConflictingSessionIDs: []uuid.UUID{}, TerminatingSessionIDs: []uuid.UUID{}}, nil
	}
	if !found {
		return agent.MoveResult{}, errcode.NewEntity(entity.ResourceGroupKind{}.Type(), errcode.Update, errcode.NotFound)
	}
	if !sameCluster(placed.ExecutionEnvironmentID, cluster) {
		return agent.MoveResult{}, agent.MoveOtherCluster()
	}
	// A replica without a session cannot be ended by the move, so force does not pass it.
	running, err := s.q.DeploymentsRunningReplicasOnAgent(ctx, tx, &in.ID)
	if err != nil {
		return agent.MoveResult{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if len(running) > 0 {
		return agent.MoveResult{}, agent.MoveBlockedByReplicas(agent.IDs(running))
	}
	held, err := s.holders(ctx, tx, in)
	if err != nil {
		return agent.MoveResult{}, err
	}
	res := agent.MoveResult{ConflictingSessionIDs: held.sessions, TerminatingSessionIDs: []uuid.UUID{}}
	if len(held.sessions)+len(held.deployments) > 0 {
		if !in.Force {
			return agent.MoveResult{}, agent.MoveBlocked(held.sessions, len(held.deployments))
		}
		if res.TerminatingSessionIDs, err = s.release(ctx, tx, in.ID, held); err != nil {
			return agent.MoveResult{}, err
		}
	}
	moved, err := s.q.MoveAgent(ctx, tx, sqlgen.MoveAgentParams{ID: in.ID, ResourceGroupID: in.ResourceGroupID})
	if err != nil {
		return agent.MoveResult{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	err = s.graph.Transfer(ctx, tx, in.ID.Runtime(), graph.Move{From: []entity.RuntimeID{cur.ResourceGroupID.Runtime()}, To: []entity.RuntimeID{in.ResourceGroupID.Runtime()}})
	if err != nil {
		return agent.MoveResult{}, err
	}
	if res.Agent, err = s.complete(ctx, tx, sqlgen.GetAgentRow(moved), errcode.Update); err != nil {
		return agent.MoveResult{}, err
	}
	return res, nil
}

func (w moveWrite) AuditTargets(agent.MoveResult) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.ID.Runtime()}
}

// sameCluster reports whether a and b are the same execution environment, or both none.
func sameCluster(a, b *entity.ExecutionEnvironmentID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// held are the unfinished sessions and the deployments that block the move of an agent.
type held struct {
	sessions    []uuid.UUID
	deployments []uuid.UUID
}

// holders returns the unfinished sessions that run a kernel on the agent or that designate it
// from another resource group, and the deployments of another group that designate it.
func (s *Store) holders(ctx context.Context, tx pgx.Tx, in agent.MoveInput) (held, error) {
	id := in.ID
	sessions, err := s.q.SessionsHoldingAgent(ctx, tx, sqlgen.SessionsHoldingAgentParams{AgentID: &id, ResourceGroupID: in.ResourceGroupID})
	if err != nil {
		return held{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	deployments, err := s.q.DeploymentsDesignatingAgent(ctx, tx, sqlgen.DeploymentsDesignatingAgentParams{AgentID: id, ResourceGroupID: in.ResourceGroupID})
	if err != nil {
		return held{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	return held{sessions: agent.IDs(sessions), deployments: agent.IDs(deployments)}, nil
}

// release sets the sessions to be terminated, records the change of their desired state and
// deletes the designations of the agent. It returns the sessions it set.
func (s *Store) release(ctx context.Context, tx pgx.Tx, id entity.AgentID, h held) ([]uuid.UUID, error) {
	sessions, deployments := h.sessions, h.deployments
	op := errcode.Update
	terminated, err := s.q.RequestSessionsTerminated(ctx, tx, sessions)
	if err != nil {
		return nil, db.TranslateError(err, agent.Type(), op)
	}
	out := make([]uuid.UUID, 0, len(terminated))
	for _, t := range terminated {
		out = append(out, t.ID.UUID())
		if t.Previous == "terminated" {
			continue
		}
		err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
			Target: t.ID.Runtime(), From: lifecycle.DesiredState(t.Previous), To: lifecycle.DesiredState("terminated"),
		})
		if err != nil {
			return nil, err
		}
	}
	if err := s.q.DeleteSessionDesignations(ctx, tx, sqlgen.DeleteSessionDesignationsParams{AgentID: id, SessionIds: sessions}); err != nil {
		return nil, db.TranslateError(err, agent.Type(), op)
	}
	if err := s.q.DeleteDeploymentDesignations(ctx, tx, sqlgen.DeleteDeploymentDesignationsParams{AgentID: id, DeploymentIds: deployments}); err != nil {
		return nil, db.TranslateError(err, agent.Type(), op)
	}
	return out, nil
}
