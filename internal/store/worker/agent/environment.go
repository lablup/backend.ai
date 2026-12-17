package workeragent

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// ReportFromEnvironment stores the report of a node an execution environment observed, as
// Report does, and sets the environment of the agent. The write is conditioned in its
// transaction:
//
//   - The lease of the environment is held by w.Lease.Holder with w.Lease.Term and has not
//     expired, and stays so until the write commits. A write under an old term is the conflict
//     agent.StaleLease and changes nothing.
//   - When w.Expected is set, the agent holds that resourceVersion; another one is the
//     conflict agent.VersionMoved. An agent that does not exist yet holds none.
//   - The resourceVersion of the report is stored with the agent when the report is applied; a
//     report older than the stored observation changes nothing, as for Report.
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
	if w.Expected != nil {
		stored, found, err := db.Optional(s.q.AgentResourceVersion(ctx, tx, r.Name))
		if err != nil {
			return agent.ReportResult{}, db.TranslateError(err, agent.Type(), errcode.Update)
		}
		if found && (!stored.Valid || stored.String != *w.Expected) {
			return agent.ReportResult{}, agent.VersionMoved(r.Name)
		}
	}
	res, err := s.report(ctx, tx, r)
	if err != nil || !res.Applied {
		return res, err
	}
	cur, err := s.q.GetAgentByName(ctx, tx, r.Name)
	if err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	env := w.Environment
	version := pgtype.Text{String: r.ResourceVersion, Valid: r.ResourceVersion != ""}
	err = s.q.SetAgentEnvironment(ctx, tx, sqlgen.SetAgentEnvironmentParams{ID: cur.ID, EnvironmentID: &env, ResourceVersion: version})
	return res, db.TranslateError(err, agent.Type(), errcode.Update)
}
