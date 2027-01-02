package workeragent

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// ReportFromEnvironment stores the report of a node an execution environment observed, as
// Report does, sets the environment and the node label value of the agent and puts the agent in
// its resource group: the group that selects the value of the node in the environment, or the
// group of an environment without a node label key (w.ResourceGroup), where the value is NULL. The write is conditioned in its transaction:
//
//   - The lease of the environment is held by w.Lease.Holder with w.Lease.Term and has not
//     expired, and stays so until the write commits. A write under an old term is the conflict
//     agent.StaleLease and changes nothing.
//   - The fence against an older report is the observation time: a report not newer than the
//     stored one changes nothing, as for Report. The lease term keeps a worker that lost the
//     lease from writing; the observation time keeps the reports of one holder in order.
//   - The group is locked until the commit, so it stays in the environment until then. A change
//     of its cluster waits, and one that committed first leaves the environment without the group.
//   - A new agent registers in that group. When no group selects its value, or no group belongs to
//     an environment without a key, it is not made, which is not an error. A known agent keeps its
//     group then.
//   - A known agent of another group moves to it, with its permission graph node, so a change
//     reaches it at its next report. An agent that runs a kernel of an unfinished session does
//     not move; the rest of the report is stored, and a report after the sessions ended moves it.
func (s *Store) ReportFromEnvironment(ctx context.Context, w agent.EnvironmentWrite, r agent.Report) (agent.ReportResult, error) {
	if err := r.Validate(); err != nil {
		return agent.ReportResult{}, err
	}
	var res agent.ReportResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.reportFromEnvironment(ctx, tx, w, r)
		return err
	})
	if err == nil {
		s.fillAfterReport(ctx, r, res)
	}
	return res, err
}

func (s *Store) reportFromEnvironment(ctx context.Context, tx pgx.Tx, w agent.EnvironmentWrite, r agent.Report) (agent.ReportResult, error) {
	_, held, err := db.Optional(s.q.LockEnvironmentLease(ctx, tx, sqlgen.LockEnvironmentLeaseParams{Name: w.Lease.Name, Holder: w.Lease.Holder, Term: w.Lease.Term}))
	if err != nil {
		return agent.ReportResult{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if !held {
		return agent.ReportResult{}, agent.StaleLease(w.Lease)
	}
	env := w.Environment
	to, err := s.placement(ctx, tx, w, r)
	if err != nil {
		return agent.ReportResult{}, err
	}
	res, err := s.report(ctx, tx, r, registration{group: to.group})
	if err != nil || !res.Applied {
		return res, err
	}
	cur, err := s.q.GetAgentByName(ctx, tx, r.Name)
	if err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if err := s.q.SetAgentEnvironment(ctx, tx, sqlgen.SetAgentEnvironmentParams{ID: cur.ID, EnvironmentID: &env, NodeLabelValue: text(to.label)}); err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	res.AgentID, res.ResourceGroupID, res.Schedulable = cur.ID, cur.ResourceGroupID, cur.Schedulable
	if to.group == nil || cur.ResourceGroupID == *to.group {
		return res, nil
	}
	// The update of the columns of the report holds the row lock of the agent until the commit, so
	// this statement sees every assignment committed before it and none is added after it.
	busy, err := s.q.AgentRunsUnfinishedWork(ctx, tx, &cur.ID)
	if err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if busy {
		return res, nil
	}
	if err := s.q.MoveAgentToGroup(ctx, tx, sqlgen.MoveAgentToGroupParams{ID: cur.ID, ResourceGroupID: *to.group}); err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	res.ResourceGroupID = *to.group
	err = s.graph.Transfer(ctx, tx, cur.ID.Runtime(), graph.Move{From: []entity.RuntimeID{cur.ResourceGroupID.Runtime()}, To: []entity.RuntimeID{to.group.Runtime()}})
	return res, err
}

// placement is where the node of a report belongs.
type placement struct {
	// group is nil when no group selects the value of the node, or none belongs to the environment.
	group *entity.ResourceGroupID
	// label is the value the agent keeps, nil in an environment without a node label key.
	label *string
}

// placement is, in an environment with a node label key, the group that selects the value of the
// node and that value, else the group of the environment.
func (s *Store) placement(ctx context.Context, tx pgx.Tx, w agent.EnvironmentWrite, r agent.Report) (placement, error) {
	labeled, _, err := db.Optional(s.q.EnvironmentHasNodeLabels(ctx, tx, w.Environment))
	if err != nil {
		return placement{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if !labeled {
		return s.clusterPlacement(ctx, tx, w)
	}
	value := ""
	if r.NodeLabelValue != nil {
		value = *r.NodeLabelValue
	}
	group, found, err := db.Optional(s.q.NodeLabelGroup(ctx, tx, sqlgen.NodeLabelGroupParams{EnvironmentID: w.Environment, Value: value}))
	if err != nil {
		return placement{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if !found {
		return placement{label: &value}, nil
	}
	return placement{group: &group, label: &value}, nil
}

// clusterPlacement is the group of an environment without a node label key, none when the group
// read before the transaction no longer belongs to the environment.
func (s *Store) clusterPlacement(ctx context.Context, tx pgx.Tx, w agent.EnvironmentWrite) (placement, error) {
	if w.ResourceGroup == nil {
		return placement{}, nil
	}
	group, found, err := db.Optional(s.q.ClusterGroup(ctx, tx, sqlgen.ClusterGroupParams{ID: *w.ResourceGroup, EnvironmentID: &w.Environment}))
	if err != nil {
		return placement{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if !found {
		return placement{}, nil
	}
	return placement{group: &group}, nil
}
