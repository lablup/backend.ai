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
// Report does, sets the environment of the agent and puts the agent in the resource group of
// the environment. The write is conditioned in its transaction:
//
//   - The lease of the environment is held by w.Lease.Holder with w.Lease.Term and has not
//     expired, and stays so until the write commits. A write under an old term is the conflict
//     agent.StaleLease and changes nothing.
//   - The fence against an older report is the observation time: a report not newer than the
//     stored one changes nothing, as for Report. The lease term keeps a worker that lost the
//     lease from writing; the observation time keeps the reports of one holder in order.
//   - A new agent registers in the resource group w.ResourceGroup. A known agent of another
//     group moves to it, with its permission graph node, so a change of the group of the
//     environment reaches its agents at their next report. An agent that runs a kernel of an
//     unfinished session does not move; the rest of the report is stored, and a report after the
//     sessions ended moves it.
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
	group := w.ResourceGroup
	res, err := s.report(ctx, tx, r, &group)
	if err != nil || !res.Applied {
		return res, err
	}
	cur, err := s.q.GetAgentByName(ctx, tx, r.Name)
	if err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	env := w.Environment
	if err := s.q.SetAgentEnvironment(ctx, tx, sqlgen.SetAgentEnvironmentParams{ID: cur.ID, EnvironmentID: &env}); err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if cur.ResourceGroupID == group {
		return res, nil
	}
	// The update of the columns of the report holds the row lock of the agent until the commit, so
	// this statement sees every assignment committed before it and none is added after it.
	busy, err := s.q.AgentRunsUnfinishedSession(ctx, tx, &cur.ID)
	if err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if busy {
		return res, nil
	}
	if err := s.q.MoveAgentToGroup(ctx, tx, sqlgen.MoveAgentToGroupParams{ID: cur.ID, ResourceGroupID: group}); err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	err = s.graph.Transfer(ctx, tx, cur.ID.Runtime(), graph.Move{From: []entity.RuntimeID{cur.ResourceGroupID.Runtime()}, To: []entity.RuntimeID{group.Runtime()}})
	return res, err
}
