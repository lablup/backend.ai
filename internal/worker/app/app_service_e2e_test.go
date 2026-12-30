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
	fail  bool
	asked []uuid.UUID
}

func (c *serviceCluster) DeleteAppServices(ctx context.Context, env *entity.ExecutionEnvironmentID, groups []appaddress.Group) error {
	var at uuid.UUID
	if env != nil {
		at = env.UUID()
	}
	c.asked = append(c.asked, at)
	if c.fail {
		c.fail = false
		return errors.New("no answer")
	}
	return c.a.env.AppAddress.DeleteAppServices(ctx, groups)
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

// A purge that comes before the job keeps where each Service is, and the record goes with the
// Service.
func TestTheServiceOfAPurgedDeploymentIsDeleted(t *testing.T) {
	a := newAddressed(t)
	frontend, gateway := a.publish("public", "apps.example.com")
	a.ingressGateway(gateway)
	group := a.primaryGroup()
	a.pass()
	a.wantService(group, true, "written")

	user := a.scan(`SELECT id FROM users WHERE id = $1`, a.owner)
	actor := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](user), Role: rbac.Superadmin}
	admin := requestctx.WithClientIP(requestctx.WithRequestID(context.Background(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	admin = requestctx.WithActor(admin, requestctx.UserActor(actor, actor))
	store := deploymentstoretest.New(t, a.pool)
	id := entity.NewID[entity.DeploymentKind](a.dep)
	if _, err := store.Terminate(admin, id, deployment.TerminateInput{Force: true}); err != nil {
		t.Fatal(err)
	}
	a.pass()
	a.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 minutes' WHERE id = $1`, frontend)
	cluster, run := a.serviceJob()
	// The group ended within the grace: the frontends go and its Service stays.
	run()
	a.wantService(group, true, "within the grace")
	if _, err := store.Purge(admin, id); err != nil {
		t.Fatal(err)
	}

	cluster.fail = true
	run()
	a.wantService(group, true, "no answer")
	run()
	a.wantService(group, false, "after the purge")
	if len(cluster.asked) != 2 || cluster.asked[1] != a.cluster {
		t.Fatalf("asked in %v, want %s", cluster.asked, a.cluster)
	}
	if n := a.text(`SELECT count(*)::text FROM runtime_objects WHERE external_kind = 'app_service'`); n != "0" {
		t.Fatalf("records left = %s", n)
	}
}
