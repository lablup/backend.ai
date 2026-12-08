package purge

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// Spec is what an entity declares for its purge. The store of the entity implements it.
type Spec interface {
	Type() entity.Type
	// Candidates returns at most limit rows with `desired_state IS NOT NULL` whose next
	// attempt time in the retry record has come.
	Candidates(ctx context.Context, l worker.Lease, limit int) ([]entity.RuntimeID, error)
	// Current reads the state of the row; false means there is no row.
	Current(ctx context.Context, id entity.RuntimeID) (worker.PurgeState, bool, error)
	// BeginPurging moves the row from `from` to `purging` and writes the history row, on the
	// condition of the previous state and the lease term; false means no row changed.
	BeginPurging(ctx context.Context, l worker.Lease, id entity.RuntimeID, from lifecycle.State) (bool, error)
	// Finish counts the children and, when none is left, cleans up, deletes the row and
	// writes the history row `purging` to `purged`, in one transaction. It returns the
	// number of children left and whether it applied.
	Finish(ctx context.Context, l worker.Lease, id entity.RuntimeID) (int64, bool, error)
}
