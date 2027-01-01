package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	"github.com/lablup/backend.ai/internal/worker/app"
	"github.com/lablup/backend.ai/internal/worker/environment"
	sessionappjob "github.com/lablup/backend.ai/internal/worker/periodic/sessionapp"
)

// appEnv is the session store of the API server and a worker on a fake environment.
type appEnv struct {
	*storeComputeEnv
	fake *environment.FakeEnvironment
}

func newAppEnv(t *testing.T) appEnv {
	t.Helper()
	e := newStoreComputeEnv(t)
	e.ProvisionUser(t)
	// The start of an app makes its ingress in the default group.
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, e.Pool, e.Domain, e.Project)
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "64", e.Mem: "68719476736"})
	return appEnv{storeComputeEnv: e, fake: environment.NewFakeEnvironment("local")}
}

// start runs a worker that passes one app request at a time until stop or the test ends.
func (e appEnv) start(t *testing.T, holder string) (stop func()) {
	t.Helper()
	return e.startPolling(t, holder, 50*time.Millisecond)
}

// startPolling is start with interval as the time between two reads for requests.
func (e appEnv) startPolling(t *testing.T, holder string, interval time.Duration) (stop func()) {
	t.Helper()
	c, err := app.Options{
		Postgres: db.Options{URL: dbtest.URL(t, e.Pool)},
		Holder:   holder,
		// The worker takes its leases this far apart, 1s by default, to spread them over
		// servers. One worker with the default holds its last Machine more than 20s after
		// its start.
		AcquireDelay: time.Millisecond,
		Machine:      reconcile.Options{PollInterval: 100 * time.Millisecond, ScanGap: 20 * time.Millisecond},
		AppRequests:  sessionappjob.Options{Concurrency: 1, Interval: interval},
		Environments: &app.EnvironmentsOptions{Default: e.fake},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := w.Stop(ctx); err != nil {
			t.Errorf("stop: %v", err)
		}
	}
	t.Cleanup(stop)
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return stop
}

// wait waits until the value sql reads for id is want.
func (e appEnv) wait(t *testing.T, sql string, id uuid.UUID, want string) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		var got string
		if err := e.Pool.QueryRow(t.Context(), sql, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got == want {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("%s of %s = %s, want %s", sql, id, got, want)
		case <-tick.C:
		}
	}
}

// running creates a session with the apps through the API store and waits until it runs.
func (e appEnv) running(t *testing.T, name string) entity.SessionID {
	t.Helper()
	project := entity.NewID[entity.ProjectKind](e.Project)
	group := entity.NewID[entity.ResourceGroupKind](e.Group)
	image := entity.NewID[entity.ImageKind](e.Image)
	s, err := e.store.Create(e.admin, session.CreateInput{
		ProjectID: project, Name: &name, ResourceGroupID: &group,
		KernelGroup: session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{storeSlot("cpu", "1"), storeSlot("mem", "1073741824")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, `SELECT state FROM sessions WHERE id = $1`, s.ID.UUID(), "running")
	e.Exec(t, `INSERT INTO session_apps (session_id, name, protocol, port) VALUES (@id, 'a', 'http', 8001), (@id, 'b', 'http', 8002) ON CONFLICT DO NOTHING`,
		pgx.NamedArgs{"id": s.ID.UUID()})
	return s.ID
}

func (e appEnv) startApp(t *testing.T, id entity.SessionID, name string) session.AppRequest {
	t.Helper()
	r, err := e.store.StartApp(e.admin, id, session.StartAppInput{Name: name, Environ: []session.EnvironInput{{Key: "TOKEN", Value: "s3cr3t-value"}}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (e appEnv) finished(t *testing.T, r session.AppRequest, status session.AppRequestStatus) {
	t.Helper()
	e.wait(t, `SELECT status FROM session_app_requests WHERE id = $1`, r.ID.UUID(), string(status))
}

// A request recorded by the API server succeeds, and one the app answers with a failure fails
// with its reason.
func TestTheWorkerPassesTheAppRequestsToTheKernel(t *testing.T) {
	t.Parallel()
	e := newAppEnv(t)
	e.start(t, "apps")
	id := e.running(t, "apps")

	ok := e.startApp(t, id, "a")
	e.finished(t, ok, session.AppRequestSucceeded)
	target := session.AppTarget{Kernel: ok.KernelID, SessionID: id, AppName: "a"}
	if _, running := e.fake.Kernel.RunningApp(target); !running {
		t.Error("the app does not run")
	}

	e.fake.Kernel.FailApp(session.AppTarget{Kernel: ok.KernelID, SessionID: id, AppName: "b"}, "the port did not open")
	failed := e.startApp(t, id, "b")
	e.finished(t, failed, session.AppRequestFailed)
	read, err := e.store.GetAppRequest(e.admin, failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.ErrorMessage == nil || *read.ErrorMessage != "the port did not open" {
		t.Errorf("reason = %v", read.ErrorMessage)
	}
}

// The notification of the API store has the worker pass a request without waiting for its poll.
func TestARecordedRequestWakesTheWorker(t *testing.T) {
	t.Parallel()
	e := newAppEnv(t)
	wake, err := wakeup.New(e.Pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sent := make(chan error, 1)
	go func() { sent <- wake.Run(ctx) }()
	// The deferred cancel runs before the cleanups.
	t.Cleanup(func() {
		if err := <-sent; err != nil {
			t.Errorf("send the wake-ups: %v", err)
		}
	})
	e.store = newSessionStore(t, e.Pool, wake)
	e.startPolling(t, "woken", time.Hour)
	id := e.running(t, "apps")

	// The first request may be found by the read at the start of the routine; once it ends the
	// routine runs and waits for its poll.
	e.finished(t, e.startApp(t, id, "a"), session.AppRequestSucceeded)
	e.finished(t, e.startApp(t, id, "b"), session.AppRequestSucceeded)
	stopped, err := e.store.StopApp(e.admin, id, "a")
	if err != nil {
		t.Fatal(err)
	}
	e.finished(t, stopped, session.AppRequestSucceeded)
}

// An app that does not answer keeps no kernel from being created, and a worker that restarts
// during the call handles the request again.
func TestAnAppThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	e := newAppEnv(t)
	stop := e.start(t, "first")
	id := e.running(t, "apps")
	entered, release := make(chan struct{}, 16), make(chan struct{})
	e.fake.Kernel.HoldApps(entered, release)
	held := e.startApp(t, id, "a")
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the app was not called")
	}

	e.running(t, "while-held")

	stop()
	e.finished(t, held, session.AppRequestRunning)
	e.start(t, "second")
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the request was not handled again")
	}
	close(release)
	e.finished(t, held, session.AppRequestSucceeded)
}
