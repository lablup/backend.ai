package entitysharestore_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
)

// waitForLockWaits returns when n backends of the database wait on a lock.
func (f *fixture) waitForLockWaits(ctx context.Context, t *testing.T, n int) {
	t.Helper()
	for waiting := 0; waiting < n; {
		err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		if err != nil {
			t.Fatalf("waiting for %d lock waits: %v", n, err)
		}
	}
}

// A purge of a deployment waits for an offer of it that is under way, and removes the share and
// its node with the deployment.
func TestAPurgeRemovesAShareOfferedWhileItRuns(t *testing.T) {
	f := newFixture(t)
	dep, _ := f.insertDeployment(t, "terminated")
	purger := deploymentstoretest.New(t, f.pool)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	var offerErr, purgeErr error
	func() {
		defer wg.Wait()
		// The offer waits on the node of the deployment when it writes the node of the share.
		hold, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
		if _, err := hold.Exec(ctx, `SELECT id FROM virtual_entities WHERE entity_type = 'deployment' AND entity_id = $1 FOR UPDATE`, dep.UUID); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() { _, offerErr = f.offerCapped(dep, rbac.PermissionRead) })
		f.waitForLockWaits(ctx, t, 1)
		wg.Go(func() {
			_, purgeErr = purger.Purge(actorCtx(f.sharer, rbac.Superadmin), entity.NewID[entity.DeploymentKind](dep.UUID))
		})
		f.waitForLockWaits(ctx, t, 2)
	}()
	if offerErr != nil || purgeErr != nil {
		t.Fatalf("offer = %v, purge = %v", offerErr, purgeErr)
	}
	var shares, nodes int
	err := f.pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM entity_shares WHERE target_entity_type = 'deployment' AND target_entity_id = $1),
		(SELECT count(*) FROM virtual_entities WHERE entity_type = 'entity_share')`, dep.UUID).Scan(&shares, &nodes)
	if err != nil || shares != 0 || nodes != 0 {
		t.Fatalf("shares, share nodes left = %d, %d, %v", shares, nodes, err)
	}
}
