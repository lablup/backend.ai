package app_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/reconcile"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	deploymentstoretest "github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
)

// serviceCluster deletes the routes and Services of the fake environment of an addressed
// deployment and records where the Services were asked for.
type serviceCluster struct {
	releasedRoutes
	a *addressed
	// fail fails the next delete of Services.
	fail bool
	// during runs inside the next delete of Services.
	during func()
	asked  []uuid.UUID
}

func (c *serviceCluster) DeleteEndpoint(ctx context.Context, env *entity.ExecutionEnvironmentID, target appaddress.EndpointTarget) error {
	var at uuid.UUID
	if env != nil {
		at = env.UUID()
	}
	c.asked = append(c.asked, at)
	if f := c.during; f != nil {
		c.during = nil
		f()
	}
	if c.fail {
		c.fail = false
		return errors.New("no answer")
	}
	return c.a.env.AppAddress.DeleteEndpoint(ctx, target)
}

func (a *addressed) serviceJob() (*serviceCluster, func()) {
	a.t.Helper()
	store, err := workerreleasedfrontend.New(a.pool, releasedWaker{})
	if err != nil {
		a.t.Fatal(err)
	}
	cluster := &serviceCluster{releasedRoutes: releasedRoutes{}, a: a}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: store, Routes: cluster, Runtimes: cluster, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{})
	if err != nil {
		a.t.Fatal(err)
	}
	return cluster, func() {
		a.t.Helper()
		if err := job.Once(workerContext(a.t)); err != nil {
			a.t.Fatal(err)
		}
	}
}

func (a *addressed) primaryGroup() uuid.UUID {
	return a.scan(`SELECT id FROM replica_groups WHERE deployment_id = $1`, a.dep)
}

func (a *addressed) wantService(group uuid.UUID, kept bool, when string) {
	a.t.Helper()
	if _, ok := a.env.AppAddress.Service(appaddress.Group{ID: group}); ok != kept {
		a.t.Fatalf("%s: Service = %v, want %v", when, ok, kept)
	}
}

func (a *addressed) record(group uuid.UUID) string {
	return a.text(`SELECT coalesce((SELECT observed_state FROM runtime_objects WHERE external_kind = 'app_service' AND external_id = $1), '')`,
		group.String())
}

func (a *addressed) age(group uuid.UUID) {
	a.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 minutes' WHERE id = $1`, group)
}

// The Service of a group goes once the group ends and every frontend of its deployment is applied
// without it. A failed delete is tried again, and the Service of another group stays.
func TestTheServiceOfAnEndedGroupGoesOnceItsFrontendsApply(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, gateway := a.publish("public", "apps.example.com")
	a.ingressGateway(gateway)
	kept := a.primaryGroup()
	sessions := a.scan(`INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
		VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, a.proj, a.owner)
	ended := a.scan(`INSERT INTO replica_groups (deployment_id, session_group_id, traffic_weight, state, state_changed_at)
		VALUES ($1, $2, 40, 'ready', now()) RETURNING id`, a.dep, sessions)
	a.pass()
	a.wantService(ended, true, "written")
	cluster, run := a.serviceJob()

	a.exec(`UPDATE replica_groups SET state = 'terminating', traffic_weight = 0 WHERE id = $1`, ended)
	a.age(ended)
	for _, state := range []string{"pending", "failed", "releasing"} {
		// A releasing one is left in place by the grace of its release.
		a.exec(`UPDATE ingress_frontends SET state = $2, changed_at = now() WHERE id = $1`, frontend, state)
		run()
		a.wantService(ended, true, "a frontend is "+state)
	}
	a.pend(frontend)
	a.pass()
	a.wantAddress(frontend, "applied", a.text(`SELECT url FROM ingress_frontends WHERE id = $1`, frontend), "")

	a.exec(`UPDATE replica_groups SET state_changed_at = now() WHERE id = $1`, ended)
	run()
	a.wantService(ended, true, "within the grace")
	a.age(ended)
	// A deployment that is to be terminated keeps them while it has any frontend.
	a.exec(`UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, a.dep)
	run()
	a.wantService(ended, true, "the deployment is ending")
	a.exec(`UPDATE deployments SET desired_state = 'ready' WHERE id = $1`, a.dep)

	cluster.fail = true
	run()
	if got := a.record(ended); got != "delete_failed" {
		t.Fatalf("record = %q", got)
	}
	run()
	a.wantService(ended, false, "tried again")
	a.wantService(kept, true, "of another group")
	if got := a.record(ended); got != "deleted" {
		t.Fatalf("record = %q", got)
	}
	run()
	if len(cluster.asked) != 2 || cluster.asked[0] != a.cluster {
		t.Fatalf("asked in %v, want twice in %s", cluster.asked, a.cluster)
	}
}

// endedDeployment is an addressed deployment that was forced to end, its frontends released and
// due.
type endedDeployment struct {
	*addressed
	group uuid.UUID
	store *deploymentstore.Store
	admin context.Context
	id    entity.DeploymentID
}

func newEndedDeployment(t *testing.T) endedDeployment {
	t.Helper()
	a := newAddressed(t)
	frontend, gateway := a.publish("public", "apps.example.com")
	a.ingressGateway(gateway)
	group := a.primaryGroup()
	a.pass()
	a.wantService(group, true, "written")

	actor := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](a.owner), Role: rbac.Superadmin}
	admin := requestctx.WithClientIP(requestctx.WithRequestID(context.Background(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	e := endedDeployment{
		addressed: a, group: group, store: deploymentstoretest.New(t, a.pool),
		admin: requestctx.WithActor(admin, requestctx.UserActor(actor, actor)), id: entity.NewID[entity.DeploymentKind](a.dep),
	}
	if _, err := e.store.Terminate(e.admin, e.id, deployment.TerminateInput{Force: true}); err != nil {
		t.Fatal(err)
	}
	a.pass()
	a.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 minutes' WHERE id = $1`, frontend)
	return e
}

func (e endedDeployment) purge() {
	e.t.Helper()
	if _, err := e.store.Purge(e.admin, e.id); err != nil {
		e.t.Fatal(err)
	}
}

func (a *addressed) wantNoRecord() {
	a.t.Helper()
	if n := a.text(`SELECT count(*)::text FROM runtime_objects WHERE external_kind = 'app_service'`); n != "0" {
		a.t.Fatalf("records left = %s", n)
	}
}

// A purge that comes before the job keeps where each Service is, and the record goes with the
// Service.
func TestTheServiceOfAPurgedDeploymentIsDeleted(t *testing.T) {
	t.Parallel()
	e := newEndedDeployment(t)
	e.exec(`INSERT INTO execution_environments (id, name, kind) VALUES ($1, 'purged', 'fake')`, e.cluster)
	cluster, run := e.serviceJob()
	// The group ended within the grace: the frontends go and its Service stays.
	run()
	e.wantService(e.group, true, "within the grace")
	e.purge()

	cluster.fail = true
	run()
	e.wantService(e.group, true, "no answer")
	run()
	e.wantService(e.group, false, "after the purge")
	if len(cluster.asked) != 2 || cluster.asked[1] != e.cluster {
		t.Fatalf("asked in %v, want %s", cluster.asked, e.cluster)
	}
	e.wantNoRecord()
}

// A purge that comes between the read of a group and the record of its delete leaves no record.
func TestAPurgeDuringTheDeleteOfAServiceLeavesNoRecord(t *testing.T) {
	t.Parallel()
	e := newEndedDeployment(t)
	cluster, run := e.serviceJob()
	run()
	e.age(e.group)
	cluster.during = e.purge
	run()
	e.wantService(e.group, false, "deleted")
	e.wantNoRecord()
}

// The record of a purged group goes when its execution environment is deleted, and the cluster is
// not asked.
func TestTheRecordOfAServiceGoesWithItsDeletedEnvironment(t *testing.T) {
	t.Parallel()
	e := newEndedDeployment(t)
	cluster, run := e.serviceJob()
	run()
	// The harness skips the foreign keys, so the environment of the resource group has no row.
	e.purge()
	run()
	if len(cluster.asked) != 0 {
		t.Fatalf("asked in %v", cluster.asked)
	}
	e.wantNoRecord()
}
