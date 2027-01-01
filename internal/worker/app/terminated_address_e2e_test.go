package app_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
)

// A forced termination ends the deployment at once, and the job still deletes the routes and the
// rows of its addresses.
func TestTheAddressesOfAForcedTerminationAreClosedAfterTheDeploymentEnded(t *testing.T) {
	t.Parallel()
	e := newStoreDeploymentEnv(t)
	d, err := e.store.Create(e.admin, e.PlainComponent(t, "web", []int32{8000}).Create)
	if err != nil {
		t.Fatal(err)
	}
	var frontend uuid.UUID
	err = e.Pool.QueryRow(e.admin, `SELECT f.id FROM ingresses i JOIN ingress_frontends f ON f.ingress_id = i.id
		WHERE i.entity_id = $1`, d.ID.UUID()).Scan(&frontend)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{Force: true}); err != nil {
		t.Fatal(err)
	}
	// The deployment Machine ends a forced one at once. The job waits a minute after the release.
	e.exec(t, `UPDATE deployments SET state = 'terminated', terminated_at = now() WHERE id = $1`, d.ID.UUID())
	e.exec(t, `UPDATE ingress_frontends SET changed_at = now() - interval '2 minutes' WHERE id = $1`, frontend)

	store, err := workerreleasedfrontend.New(e.Pool, releasedWaker{})
	if err != nil {
		t.Fatal(err)
	}
	routes := releasedRoutes{}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: store, Routes: routes, Runtimes: routes, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(workerContext(t)); err != nil {
		t.Fatal(err)
	}
	if _, ok := routes[frontend]; !ok {
		t.Fatalf("routes deleted = %v", routes)
	}
	if n := e.count(t, `SELECT (SELECT count(*) FROM ingress_frontends) + (SELECT count(*) FROM ingresses)`); n != 0 {
		t.Fatalf("rows left = %d", n)
	}
	if _, err := e.store.Purge(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
}
