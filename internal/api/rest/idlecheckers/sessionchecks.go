package idlecheckersrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
	"github.com/lablup/backend.ai/internal/api/rest/idlecheckers/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ExcludeSessionIdleChecks leaves each session out of the checker of its pair.
func (h *Handler) ExcludeSessionIdleChecks(ctx context.Context, req gen.ExcludeSessionIdleChecksRequestObject) (gen.ExcludeSessionIdleChecksResponseObject, error) {
	res, err := h.ops.ExcludeSessions(ctx, sessionPairs(req.Body.Targets))
	if err != nil {
		return nil, err
	}
	p := sessionPayload(res)
	return gen.ExcludeSessionIdleChecks200JSONResponse(gen.ExcludeSessionIdleChecksPayload{Failed: p.Failed, Successes: p.Successes}), nil
}

// IncludeSessionIdleChecks puts each session back under the checker of its pair.
func (h *Handler) IncludeSessionIdleChecks(ctx context.Context, req gen.IncludeSessionIdleChecksRequestObject) (gen.IncludeSessionIdleChecksResponseObject, error) {
	res, err := h.ops.IncludeSessions(ctx, sessionPairs(req.Body.Targets))
	if err != nil {
		return nil, err
	}
	p := sessionPayload(res)
	return gen.IncludeSessionIdleChecks200JSONResponse(gen.IncludeSessionIdleChecksPayload{Failed: p.Failed, Successes: p.Successes}), nil
}

func sessionPairs(in []gen.SessionIdleCheckTargetInput) []idlechecker.SessionPair {
	out := make([]idlechecker.SessionPair, len(in))
	for i, t := range in {
		out[i] = idlechecker.SessionPair{
			SessionID:     entity.NewID[entity.SessionKind](t.SessionId),
			IdleCheckerID: checkerID(t.IdleCheckerId),
		}
	}
	return out
}

type sessionResult struct {
	Failed    []gen.SessionIdleCheckTargetFailure
	Successes []gen.SessionIdleCheck
}

func sessionPayload(res query.Partial[idlechecker.SessionPair, idlechecker.SessionCheck]) sessionResult {
	out := sessionResult{
		Failed:    make([]gen.SessionIdleCheckTargetFailure, 0, len(res.Failed)),
		Successes: make([]gen.SessionIdleCheck, 0, len(res.Successes)),
	}
	for _, c := range res.Successes {
		out.Successes = append(out.Successes, sessionCheckResponse(c))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.SessionIdleCheckTargetFailure{
			SessionId: f.ID.SessionID.UUID(), IdleCheckerId: f.ID.IdleCheckerID.UUID(), Message: idlecheckerapi.FailureMessage(f.Err),
		})
	}
	return out
}

func sessionCheckResponse(c idlechecker.SessionCheck) gen.SessionIdleCheck {
	out := gen.SessionIdleCheck{
		IdleCheckerId: c.IdleCheckerID.UUID(), LastStatus: gen.IdleCheckPhase(c.LastStatus), LastMessage: c.LastMessage,
		ExpireAt: c.ExpireAt, IsManual: c.IsManual, UpdatedAt: c.UpdatedAt,
	}
	if c.ManuallyTriggeredBy != nil {
		id := c.ManuallyTriggeredBy.UUID()
		out.ManuallyTriggeredBy = &id
	}
	return out
}
