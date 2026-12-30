package entitysharestore_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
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

// An offer of an ingress and the termination of its deployment take turns on the row of the
// ingress: an offer that runs first is removed with the ingress, and one that runs after finds
// nothing. The termination deletes an ingress with no address.
func TestAnOfferOfAnIngressAndTheTerminationThatDeletesItTakeTurns(t *testing.T) {
	for name, offerFirst := range map[string]bool{"offer first": true, "termination first": false} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dep, project := f.insertDeployment(t, "terminated")
			ing := f.insertIngress(t, project, dep)
			claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			var wg sync.WaitGroup
			var offerErr, releaseErr error
			func() {
				defer wg.Wait()
				// Both wait on the node of the ingress: the offer to add the node of the share,
				// the termination to remove the node of the ingress.
				hold, err := f.pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
				if _, err := hold.Exec(ctx, `SELECT id FROM virtual_entities WHERE entity_type = 'ingress' AND entity_id = $1 FOR UPDATE`, ing.UUID); err != nil {
					t.Fatal(err)
				}
				offer := func() { _, offerErr = f.offerCapped(ing, rbac.PermissionRead) }
				release := func() {
					releaseErr = pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
						_, err := claim.ReleaseTarget(ctx, tx, dep)
						return err
					})
				}
				first, second := offer, release
				if !offerFirst {
					first, second = release, offer
				}
				wg.Go(first)
				f.waitForLockWaits(ctx, t, 1)
				wg.Go(second)
				f.waitForLockWaits(ctx, t, 2)
			}()
			if releaseErr != nil {
				t.Fatalf("release = %v", releaseErr)
			}
			if offerFirst && offerErr != nil {
				t.Fatalf("offer = %v", offerErr)
			}
			if kind, _ := errcode.KindOf(offerErr); !offerFirst && kind != errcode.NotFound {
				t.Fatalf("offer = %v, want NotFound", offerErr)
			}
			var shares, nodes int
			err = f.pool.QueryRow(t.Context(), `SELECT
				(SELECT count(*) FROM entity_shares WHERE target_entity_type = 'ingress'),
				(SELECT count(*) FROM virtual_entities WHERE entity_type = 'entity_share')`).Scan(&shares, &nodes)
			if err != nil || shares != 0 || nodes != 0 {
				t.Fatalf("shares, share nodes left = %d, %d, %v", shares, nodes, err)
			}
		})
	}
}

// insertIngress adds an ingress of the target and its node in the project.
func (f *fixture) insertIngress(t *testing.T, project, target entity.RuntimeID) entity.RuntimeID {
	t.Helper()
	var id uuid.UUID
	err := f.pool.QueryRow(t.Context(), `INSERT INTO ingresses (entity_type, entity_id) VALUES ($1, $2) RETURNING id`,
		string(target.Type), target.UUID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	ing := entity.NewID[ingress.Kind](id).Runtime()
	err = pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, ing, []entity.RuntimeID{project})
	})
	if err != nil {
		t.Fatal(err)
	}
	return ing
}
