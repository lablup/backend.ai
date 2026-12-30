package environment_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// appSetup is a fake environment with one running kernel and the start of an app of it.
type appSetup struct {
	apps    *environment.AppRouter
	kernels *environment.SessionRouter
	def     *environment.FakeEnvironment
	start   session.AppStartRequest
}

func appFixture(t *testing.T) appSetup {
	t.Helper()
	def := environment.NewFakeEnvironment("default")
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, def)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	kernels := environment.NewSessionRouter(reg)
	kernel := entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7()))
	req := request(kernel.String(), nil)
	req.Kernel = kernel
	if _, err := kernels.CreateKernel(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	start := session.AppStartRequest{
		AppTarget: session.AppTarget{Kernel: kernel, SessionID: req.SessionID, AppName: "jupyter"},
		Environ:   map[string]string{"A": "b"},
	}
	return appSetup{apps: environment.NewAppRouter(reg), kernels: kernels, def: def, start: start}
}

func TestAnAppStartsAndStopsInTheFakeEnvironment(t *testing.T) {
	f := appFixture(t)
	apps, def, start := f.apps, f.def, f.start
	reply, err := apps.StartApp(t.Context(), nil, start)
	if err != nil || reply != (session.AppReply{}) {
		t.Fatalf("start = %+v, %v, want success", reply, err)
	}
	if got, ok := def.Kernel.RunningApp(start.AppTarget); !ok || got.Environ["A"] != "b" {
		t.Fatal("the app does not run with the request")
	}
	reply, err = apps.StopApp(t.Context(), nil, start.AppTarget)
	if err != nil || reply != (session.AppReply{}) {
		t.Fatalf("stop = %+v, %v, want success", reply, err)
	}
	if _, ok := def.Kernel.RunningApp(start.AppTarget); ok {
		t.Fatal("the app runs after the stop")
	}
}

func TestTheFailureAndTheRejectionOfAnAppReachTheCaller(t *testing.T) {
	f := appFixture(t)
	apps, def, start := f.apps, f.def, f.start
	def.Kernel.FailApp(start.AppTarget, "the port of the app did not open in time")
	reply, err := apps.StartApp(t.Context(), nil, start)
	want := session.AppReply{Failed: true, Reason: "the port of the app did not open in time"}
	if err != nil || reply != want {
		t.Fatalf("start = %+v, %v, want %+v", reply, err, want)
	}
	if err := def.Kernel.Kill(start.Kernel.String(), 1); err != nil {
		t.Fatal(err)
	}
	reply, err = apps.StartApp(t.Context(), nil, start)
	if err != nil || !reply.Rejected || reply.Code != session.AppCodeKernelEnded {
		t.Fatalf("start of an ended kernel = %+v, %v, want a rejection", reply, err)
	}
	other := entity.ExecutionEnvironmentID(newID())
	if _, err := apps.StartApp(t.Context(), &other, start); err == nil {
		t.Fatal("an environment that is not registered has no error to retry")
	}
}

func TestAnAppThatDoesNotAnswerTakesNoSlotOfTheEnvironment(t *testing.T) {
	f := appFixture(t)
	apps, kernels, def, start := f.apps, f.kernels, f.def, f.start
	entered, release := make(chan struct{}, 1), make(chan struct{})
	def.Kernel.HoldApps(entered, release)
	done := make(chan error, 1)
	go func() {
		_, err := apps.StartApp(t.Context(), nil, start)
		done <- err
	}()
	<-entered
	// The environment takes one call at a time, and an app call holds none of it.
	if _, err := kernels.CreateKernel(t.Context(), request("another", nil)); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
