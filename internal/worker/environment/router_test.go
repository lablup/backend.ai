package environment_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	"github.com/lablup/backend.ai/internal/worker/environment"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

type fixture struct {
	reg      *environment.Registry
	def      *environment.FakeEnvironment
	a, b     *environment.FakeEnvironment
	aID, bID entity.ExecutionEnvironmentID
}

// fakeRegistry holds the default fake environment and two registered fake environments.
func fakeRegistry(t *testing.T, concurrency int) fixture {
	t.Helper()
	f := fixture{
		def: environment.NewFakeEnvironment("default"),
		aID: entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())),
		bID: entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())),
	}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: concurrency}, f.def, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	f.reg = reg
	regs := []executionenvironment.Registration{
		{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: f.aID, Name: "env-a", Kind: executionenvironment.KindFake}},
		{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: f.bID, Name: "env-b", Kind: executionenvironment.KindFake}},
	}
	if err := reg.Sync(t.Context(), regs); err != nil {
		t.Fatal(err)
	}
	a, _ := reg.Lookup(f.aID)
	b, _ := reg.Lookup(f.bID)
	f.a, f.b = a.Env.(*environment.FakeEnvironment), b.Env.(*environment.FakeEnvironment)
	return f
}

func request(name string, env *entity.ExecutionEnvironmentID) session.KernelRequest {
	return session.KernelRequest{Name: name, EnvironmentID: env}
}

func TestKernelsReachOnlyTheRuntimeOfTheirEnvironment(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	ctx := t.Context()

	for _, c := range []struct {
		kernel string
		env    *entity.ExecutionEnvironmentID
	}{{"kernel-a", &f.aID}, {"kernel-b", &f.bID}, {"kernel-none", nil}} {
		if _, err := router.PrepareKernel(ctx, request(c.kernel, c.env)); err != nil {
			t.Fatal(err)
		}
		if _, err := router.CreateKernel(ctx, request(c.kernel, c.env)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		env     *environment.FakeEnvironment
		creates map[string]int
	}{
		{f.a, map[string]int{"kernel-a": 1, "kernel-b": 0, "kernel-none": 0}},
		{f.b, map[string]int{"kernel-a": 0, "kernel-b": 1, "kernel-none": 0}},
		{f.def, map[string]int{"kernel-a": 0, "kernel-b": 0, "kernel-none": 1}},
	} {
		for kernel, want := range c.creates {
			if got := c.env.Kernel.Creates(kernel); got != want {
				t.Errorf("creates of %s = %d, want %d", kernel, got, want)
			}
		}
	}
}

func TestAKernelOfAnUnregisteredEnvironmentIsAnError(t *testing.T) {
	f := fakeRegistry(t, 4)
	other := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	if _, err := environment.NewSessionRouter(f.reg).CreateKernel(t.Context(), request("k", &other)); err == nil {
		t.Fatal("a kernel of an unregistered environment was sent to a runtime")
	}
	if f.def.Kernel.Creates("k")+f.a.Kernel.Creates("k")+f.b.Kernel.Creates("k") != 0 {
		t.Fatal("the request reached a runtime")
	}
}

func TestObserveMergesTheRuntimesAndTerminateReachesAll(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	ctx := t.Context()
	for _, c := range []struct {
		kernel string
		env    *entity.ExecutionEnvironmentID
	}{{"kernel-a", &f.aID}, {"kernel-b", &f.bID}} {
		if _, err := router.PrepareKernel(ctx, request(c.kernel, c.env)); err != nil {
			t.Fatal(err)
		}
		if _, err := router.CreateKernel(ctx, request(c.kernel, c.env)); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := router.Observe(ctx, []string{"kernel-a", "kernel-b", "kernel-gone"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]session.ObservedState{"kernel-a": session.ObservedRunning, "kernel-b": session.ObservedRunning, "kernel-gone": session.ObservedAbsent}
	if len(reports) != len(want) {
		t.Fatalf("reports = %+v, want one for each name", reports)
	}
	for _, r := range reports {
		if r.State != want[r.Name] {
			t.Errorf("state of %s = %v, want %v", r.Name, r.State, want[r.Name])
		}
	}
	if err := router.TerminateKernel(ctx, "kernel-b"); err != nil {
		t.Fatal(err)
	}
	if f.b.Kernel.State("kernel-b") != session.ObservedTerminated {
		t.Fatalf("kernel-b state = %v, want terminated by the runtime that has it", f.b.Kernel.State("kernel-b"))
	}
}

func TestObserveFailsWhenARuntimeFails(t *testing.T) {
	f := fakeRegistry(t, 4)
	f.b.Kernel.FailNext(errors.New("unreachable"))
	if _, err := environment.NewSessionRouter(f.reg).Observe(t.Context(), []string{"k"}); err == nil {
		t.Fatal("Observe succeeded although a runtime failed, so its kernels would look absent")
	}
}

func TestNetworksAreCreatedInTheDefaultEnvironmentAndObservedEverywhere(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	id := entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
	if _, err := router.CreateNetwork(t.Context(), network.Request{ID: id}); err != nil {
		t.Fatal(err)
	}
	name := id.UUID().String()
	if f.def.Network.Creates(name) != 1 || f.a.Network.Creates(name) != 0 {
		t.Fatalf("creates default/a = %d/%d, want 1/0", f.def.Network.Creates(name), f.a.Network.Creates(name))
	}
	reports, err := router.Observe(t.Context(), []string{name})
	if err != nil || len(reports) != 1 || reports[0].State != network.ObservedCreated {
		t.Fatalf("Observe = %+v, %v, want the created network", reports, err)
	}
}

// blockingKernels blocks CreateKernel until release is closed, after it signals entered.
type blockingKernels struct {
	*fake.Kernels
	entered chan struct{}
	release chan struct{}
}

func (b blockingKernels) CreateKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error) {
	close(b.entered)
	<-b.release
	return b.Kernels.CreateKernel(ctx, r)
}

// blockingEnvironment is an Environment whose kernel runtime blocks.
type blockingEnvironment struct {
	*environment.FakeEnvironment
	kernels blockingKernels
}

func (b blockingEnvironment) Kernels() sessionmachine.Runtime { return b.kernels }

func TestACallWaitsForASlotUntilItsContextEnds(t *testing.T) {
	inner := environment.NewFakeEnvironment("default")
	def := blockingEnvironment{FakeEnvironment: inner, kernels: blockingKernels{Kernels: inner.Kernel, entered: make(chan struct{}), release: make(chan struct{})}}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, def)
	if err != nil {
		t.Fatal(err)
	}
	router := environment.NewSessionRouter(reg)
	done := make(chan error, 1)
	go func() {
		_, err := router.CreateKernel(t.Context(), request("first", nil))
		done <- err
	}()
	<-def.kernels.entered
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := router.PrepareKernel(ctx, request("second", nil)); err == nil {
		t.Fatal("a second call ran while the only slot was taken")
	}
	close(def.kernels.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
