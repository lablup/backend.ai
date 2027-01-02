package projectmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const requestChildrenPhase = "request_children"

// requestChildren asks the end or the purge of the children of a purging project.
type requestChildren struct {
	store Store
}

func (requestChildren) Phase() string { return requestChildrenPhase }

func (requestChildren) State() lifecycle.State { return lifecycle.StatePurging }

func (a requestChildren) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.RequestChildrenCandidates(ctx, b.Base, b.Max, limit+len(skip))
	if err != nil {
		return nil, err
	}
	return unskipped(ids, skip, limit), nil
}

// Apply returns Applied for a project whose children changed and Stale for any other.
func (a requestChildren) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	changed, err := a.store.RequestChildren(ctx, ids)
	if err != nil {
		return nil, err
	}
	return applied(rows, changed), nil
}

// unskipped returns at most limit of ids that are not in skip.
func unskipped(ids []entity.ProjectID, skip []entity.RuntimeID, limit int) []entity.RuntimeID {
	skipped := make(map[entity.RuntimeID]struct{}, len(skip))
	for _, s := range skip {
		skipped[s] = struct{}{}
	}
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		if _, ok := skipped[id.Runtime()]; !ok && len(out) < limit {
			out = append(out, id.Runtime())
		}
	}
	return out
}

// applied returns Applied for the rows of changed and Stale for the others.
func applied(rows []Row, changed []entity.ProjectID) []reconcile.Result {
	done := idSet(changed)
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := done[r.ID]; ok {
			kind = reconcile.Applied
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out
}
