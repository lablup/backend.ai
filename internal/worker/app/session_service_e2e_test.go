package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerreleased "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
)

// sessionCluster deletes the routes and Services of the fake runtime of a session for the job of
// the released frontends.
type sessionCluster struct {
	apps *sessionAddresses
	// failRoute and failService fail the next delete of a route and of a session Service.
	failRoute, failService bool
	// services counts the deletes of session Services that were asked for.
	services int
}

func (c *sessionCluster) DeleteAppRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, id ingressfrontend.FrontendID) error {
	if c.failRoute {
		c.failRoute = false
		return errors.New("no answer")
	}
	return c.apps.apps.DeleteAppRoute(ctx, id)
}

func (c *sessionCluster) DeleteAppServices(ctx context.Context, _ *entity.ExecutionEnvironmentID, groups []appaddress.Group) error {
	return c.apps.apps.DeleteAppServices(ctx, groups)
}

func (c *sessionCluster) DeleteSessionAppService(ctx context.Context, env *entity.ExecutionEnvironmentID, id entity.SessionID) error {
	c.services++
	if env == nil || env.UUID() != c.apps.cluster {
		return errors.New("not the cluster of the session")
	}
	if c.failService {
		c.failService = false
		return errors.New("no answer")
	}
	return c.apps.apps.DeleteSessionAppService(ctx, id)
}

func (c *sessionCluster) Loaded() bool { return true }

// pass is one pass of the job on a store made anew, as after a restart of the worker.
func (c *sessionCluster) pass() {
	t := c.apps.t
	t.Helper()
	store, err := workerreleased.New(c.apps.pool, c.apps.wake)
	if err != nil {
		t.Fatal(err)
	}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: store, Routes: c, Runtimes: c, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(workerContext(t)); err != nil {
		t.Fatal(err)
	}
}

// age moves the releases and the end of the session past the grace time of the job.
func (e *sessionAddresses) age() {
	e.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 minutes' WHERE state = 'releasing'`)
	e.exec(`UPDATE sessions SET terminated_at = now() - interval '2 minutes' WHERE id = $1 AND terminated_at IS NOT NULL`, e.id)
}

func (e *sessionAddresses) release(frontend string) {
	e.exec(`UPDATE ingress_frontends SET state = 'releasing', changed_at = now() WHERE subdomain = $1`, frontend)
}

func (e *sessionAddresses) terminate(force bool) {
	e.t.Helper()
	e.run(func() {
		e.setDesired(e.id, "terminated", force)
		e.waitState(e.id, "terminated")
	})
}

func (e *sessionAddresses) wantSessionService(when string, want bool) {
	e.t.Helper()
	if _, ok := e.apps.SessionService(e.sessionID()); ok != want {
		e.t.Fatalf("%s: Service = %t, want %t", when, ok, want)
	}
	registered := e.text(`SELECT count(*)::text FROM runtime_objects WHERE external_kind = 'session_app_service' AND external_id = $1::text`, e.id)
	if (registered == "1") != want {
		e.t.Fatalf("%s: %s registrations of the Service", when, registered)
	}
}

// addresses counts the ingresses, frontends, names, ports and registered routes of the session.
func (e *sessionAddresses) addresses() string {
	return e.text(`SELECT concat_ws('|', (SELECT count(*) FROM ingresses), (SELECT count(*) FROM ingress_frontends),
		(SELECT count(*) FROM ingress_frontend_subdomains), (SELECT count(*) FROM ingress_frontend_ports),
		(SELECT count(*) FROM runtime_objects WHERE external_kind = 'app_route'))`)
}

// retain runs the retention of sessions ended 60 days ago and reports whether the session is left.
func (e *sessionAddresses) retain() bool {
	e.t.Helper()
	e.exec(`UPDATE sessions SET terminated_at = now() - interval '60 days' WHERE id = $1`, e.id)
	setPolicy(e.t, e.pool, policySpec{"sessions", 30, true})
	if err := retentionJob(e.t, e.pool).Once(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	return e.text(`SELECT count(*)::text FROM sessions WHERE id = $1`, e.id) == "1"
}

// written is a running session with the addresses of the apps web and other written.
func written(t *testing.T) (*sessionAddresses, *sessionCluster) {
	t.Helper()
	e := newSessionAddresses(t, 1)
	e.frontend("web", e.group)
	e.frontend("other", e.group)
	e.write(session.StateRunning)
	e.wantSessionService("written", true)
	return e, &sessionCluster{apps: e}
}

func TestTheEndOfASessionClosesTheAddressesLeftAndItsService(t *testing.T) {
	t.Parallel()
	e, cluster := written(t)
	e.release("web")
	e.age()
	cluster.pass()
	if got, want := e.addresses(), "2|1|1|1|1"; got != want {
		t.Fatalf("after the release of web: %s, want %s", got, want)
	}
	e.wantSessionService("after the release of web", true)

	e.terminate(false)
	cluster.pass()
	e.wantSessionService("ended within the grace time", true)
	if !e.retain() {
		t.Fatal("purged before the addresses are closed")
	}
	e.age()
	cluster.pass()

	// The names and ports are free for another frontend.
	if got, want := e.addresses(), "0|0|0|0|0"; got != want {
		t.Fatalf("after the end: %s, want %s", got, want)
	}
	e.wantSessionService("after the end", false)
	asked := cluster.services
	cluster.pass()
	if cluster.services != asked {
		t.Fatal("a deleted Service is asked for again")
	}
	if e.retain() {
		t.Fatal("kept after the addresses are closed")
	}
}

func TestTheServiceOfARunningSessionStaysWithNoAddressAndGoesAtItsEnd(t *testing.T) {
	t.Parallel()
	e, cluster := written(t)
	e.release("web")
	e.release("other")
	e.age()
	cluster.pass()
	cluster.pass()
	e.wantSessionService("running with no address", true)
	if cluster.services != 0 {
		t.Fatalf("%d deletes of the Service of a running session", cluster.services)
	}

	e.terminate(false)
	e.age()
	cluster.pass()
	e.wantSessionService("ended", false)
}

func TestAForcedOrCancelledEndIsFinishedByAWorkerStartedAgain(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(e *sessionAddresses){
		"forced": func(e *sessionAddresses) { e.terminate(true) },
		// A session started again is pending, from which its end is a cancel.
		"cancelled": func(e *sessionAddresses) {
			e.run(func() {
				e.setDesired(e.id, "stopped", false)
				e.waitState(e.id, "stopped")
			})
			e.exec(`UPDATE sessions SET state = 'pending' WHERE id = $1`, e.id)
			// Before the worker runs: its first scan would otherwise stop the pending session.
			e.setDesired(e.id, "terminated", false)
			e.run(func() { e.waitState(e.id, "cancelled") })
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, cluster := written(t)
			end(e)
			e.wantSessionService("before the pass", true)

			e.restartWriter()
			e.age()
			cluster.pass()

			if got, want := e.addresses(), "0|0|0|0|0"; got != want {
				t.Fatalf("after the pass: %s, want %s", got, want)
			}
			e.wantSessionService("after the pass", false)
		})
	}
}

func TestAFailedDeleteOfASessionAddressIsTriedAgain(t *testing.T) {
	t.Parallel()
	e, cluster := written(t)
	e.release("other")
	e.age()
	cluster.pass()
	e.terminate(false)
	e.age()

	cluster.failRoute = true
	cluster.pass()
	e.wantSessionService("a route is left", true)
	if cluster.services != 0 {
		t.Fatal("the Service is deleted with a route left")
	}

	cluster.failService = true
	cluster.pass()
	if got, want := e.addresses(), "0|0|0|0|0"; got != want {
		t.Fatalf("after the routes: %s, want %s", got, want)
	}
	e.wantSessionService("the delete failed", true)
	if got := e.text(`SELECT observed_state FROM runtime_objects WHERE external_kind = 'session_app_service'`); got != "delete_failed" {
		t.Fatalf("observed state = %s, want delete_failed", got)
	}
	if !e.retain() {
		t.Fatal("purged with a Service left")
	}
	e.age()

	cluster.pass()
	e.wantSessionService("tried again", false)
}

func TestAnAbsentSessionServiceCountsAsDeleted(t *testing.T) {
	t.Parallel()
	e, cluster := written(t)
	e.terminate(false)
	if err := e.apps.DeleteSessionAppService(t.Context(), e.sessionID()); err != nil {
		t.Fatal(err)
	}
	e.age()

	cluster.pass()

	e.wantSessionService("after the pass", false)
}
