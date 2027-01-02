package sessionstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// waitReasons reads why each pending session of ids waits. A message is left out when the
// acting user may not read what it names. The dependency sessions of all reasons are decided in
// one call, and the resource policies in one more.
func (s *Store) waitReasons(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[entity.SessionID]*session.WaitReason, error) {
	rows, err := s.q.ListSessionWaitReasons(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	var dependencies []entity.SessionID
	var limited []uuid.UUID
	for _, r := range rows {
		switch session.WaitKind(r.Kind) {
		case session.WaitDependency, session.WaitDependencyFailed:
			if r.DependsOn != nil {
				dependencies = append(dependencies, *r.DependsOn)
			}
		case session.WaitSessionLimit, session.WaitResourceLimit:
			limited = append(limited, r.SessionID.UUID())
		case session.WaitStartTime, session.WaitNoAgent:
		}
	}
	readableSessions, err := s.readableDependencies(ctx, tx, dependencies)
	if err != nil {
		return nil, err
	}
	readableLimits, err := s.readableLimits(ctx, tx, limited)
	if err != nil {
		return nil, err
	}
	out := make(map[entity.SessionID]*session.WaitReason, len(rows))
	for _, r := range rows {
		reason := &session.WaitReason{Kind: session.WaitKind(r.Kind)}
		var shown bool
		switch reason.Kind {
		case session.WaitDependency, session.WaitDependencyFailed:
			if r.DependsOn != nil {
				_, shown = readableSessions[*r.DependsOn]
			}
		case session.WaitSessionLimit, session.WaitResourceLimit:
			_, shown = readableLimits[r.SessionID]
		case session.WaitStartTime, session.WaitNoAgent:
			shown = true
		}
		if shown {
			reason.Message = &r.Message
		}
		out[r.SessionID] = reason
	}
	return out, nil
}

// readableDependencies returns the sessions of ids the acting user may read.
func (s *Store) readableDependencies(ctx context.Context, tx pgx.Tx, ids []entity.SessionID) (map[entity.SessionID]struct{}, error) {
	out := make(map[entity.SessionID]struct{}, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	runtime := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		runtime[i] = id.Runtime()
	}
	decision, err := s.gate.Bulk(ctx, tx, session.BulkGetOperation(), runtime)
	if err != nil {
		return nil, err
	}
	for _, id := range decision.Allowed {
		out[entity.NewID[entity.SessionKind](id.UUID)] = struct{}{}
	}
	return out, nil
}

// readableLimits returns the sessions of ids whose message of a limit the acting user may read:
// there is a policy that applies to the session and the user may read every one of them.
func (s *Store) readableLimits(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[entity.SessionID]struct{}, error) {
	out := make(map[entity.SessionID]struct{}, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.ListSessionLimitPolicies(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	if len(rows) == 0 {
		return out, nil
	}
	policies := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		policies[i] = r.PolicyID.Runtime()
	}
	decision, err := s.gate.Bulk(ctx, tx, resourcepolicy.BulkGetOperation(), policies)
	if err != nil {
		return nil, err
	}
	return sessionsOfReadablePolicies(rows, decision.Denied), nil
}

// sessionsOfReadablePolicies returns the sessions of rows with no policy in denied.
func sessionsOfReadablePolicies(rows []sqlgen.ListSessionLimitPoliciesRow, denied []entity.RuntimeID) map[entity.SessionID]struct{} {
	refused := make(map[entity.RuntimeID]struct{}, len(denied))
	for _, id := range denied {
		refused[id] = struct{}{}
	}
	out := make(map[entity.SessionID]struct{}, len(rows))
	for _, r := range rows {
		out[entity.NewID[entity.SessionKind](r.SessionID)] = struct{}{}
	}
	for _, r := range rows {
		if _, ok := refused[r.PolicyID.Runtime()]; ok {
			delete(out, entity.NewID[entity.SessionKind](r.SessionID))
		}
	}
	return out
}
