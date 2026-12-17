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
)

type fixture struct {
	reg      *environment.Registry
	def      *environment.FakeEnvironment
	a, b     *environment.FakeEnvironment
	aID, bID entity.ExecutionEnvironmentID
	groupID  entity.ResourceGroupID
}

func newID() entity.ExecutionEnvironmentID {
	return entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
}

func registration(id entity.ExecutionEnvironmentID, name string, group entity.ResourceGroupID) executionenvironment.Registration {
	return executionenvironment.Registration{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: id, Name: name, Kind: executionenvironment.KindFake, ResourceGroupID: group}}
}

// fakeRegistry holds the default fake environment and two registered fake environments.
func fakeRegistry(t *testing.T, concurrency int) fixture {
	t.Helper()
	f := fixture{def: environment.NewFakeEnvironment("default"), aID: newID(), bID: newID(), groupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: concurrency}, f.def, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	f.reg = reg
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(f.aID, "env-a", f.groupID), registration(f.bID, "env-b", f.groupID)}); err != nil {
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

func target(name string, env *entity.ExecutionEnvironmentID) session.KernelTarget {
	return session.KernelTarget{Name: name, EnvironmentID: env}
}

// start prepares and creates the kernel through the router.
func start(t *testing.T, router *environment.SessionRouter, name string, env *entity.ExecutionEnvironmentID) {
	t.Helper()
	if _, err := router.PrepareKernel(t.Context(), request(name, env)); err != nil {
		t.Fatal(err)
	}
	if _, err := router.CreateKernel(t.Context(), request(name, env)); err != nil {
		t.Fatal(err)
	}
}

func TestKernelsReachOnlyTheRuntimeOfTheirEnvironment(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	start(t, router, "kernel-a", &f.aID)
	start(t, router, "kernel-b", &f.bID)
	start(t, router, "kernel-none", nil)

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

func TestTerminateAndObserveAreRoutedByTheEnvironmentOfTheKernel(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	start(t, router, "kernel-a", &f.aID)
	start(t, router, "kernel-b", &f.bID)

	reports, err := router.Observe(t.Context(), []session.KernelTarget{target("kernel-a", &f.aID), target("kernel-b", &f.bID), target("kernel-gone", &f.bID)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]session.ObservedState{}
	for _, r := range reports {
		got[r.Name] = r.State
	}
	want := map[string]session.ObservedState{"kernel-a": session.ObservedRunning, "kernel-b": session.ObservedRunning, "kernel-gone": session.ObservedAbsent}
	if len(got) != len(want) || got["kernel-a"] != want["kernel-a"] || got["kernel-b"] != want["kernel-b"] || got["kernel-gone"] != want["kernel-gone"] {
		t.Fatalf("reports = %v, want %v", got, want)
	}
	if f.a.Kernel.State("kernel-b") != session.ObservedAbsent || f.b.Kernel.State("kernel-a") != session.ObservedAbsent {
		t.Fatal("a kernel exists in a runtime other than the one of its environment")
	}
	// A kernel is only terminated where it runs.
	if err := router.TerminateKernel(t.Context(), target("kernel-b", &f.bID)); err != nil {
		t.Fatal(err)
	}
	if f.b.Kernel.Terminates("kernel-b") != 1 || f.a.Kernel.Terminates("kernel-b") != 0 || f.def.Kernel.Terminates("kernel-b") != 0 {
		t.Fatal("the terminate reached a runtime other than the one of the kernel")
	}
}

func TestAKernelOfAnUnregisteredEnvironmentFailsAloneAndIsLeftOutOfObserve(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	start(t, router, "kernel-a", &f.aID)
	missing := newID()

	if _, err := router.CreateKernel(t.Context(), request("k", &missing)); err == nil {
		t.Fatal("a kernel of an unregistered environment was sent to a runtime")
	}
	if err := router.TerminateKernel(t.Context(), target("k", &missing)); err == nil {
		t.Fatal("a terminate of an unregistered environment was sent to a runtime")
	}
	reports, err := router.Observe(t.Context(), []session.KernelTarget{target("kernel-a", &f.aID), target("k", &missing)})
	if err != nil {
		t.Fatalf("Observe = %v, want the answer of the other environment", err)
	}
	if len(reports) != 1 || reports[0].Name != "kernel-a" {
		t.Fatalf("reports = %+v, want only kernel-a: the kernel of the unregistered environment is not absent", reports)
	}
	if f.def.Kernel.Creates("k")+f.a.Kernel.Creates("k")+f.b.Kernel.Creates("k") != 0 {
		t.Fatal("the request reached a runtime")
	}
}

func TestOneFailingEnvironmentDoesNotChangeTheAnswerOfTheOthers(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	start(t, router, "kernel-a", &f.aID)
	start(t, router, "kernel-b", &f.bID)
	f.b.Kernel.FailNext(errors.New("unreachable"))

	reports, err := router.Observe(t.Context(), []session.KernelTarget{target("kernel-a", &f.aID), target("kernel-b", &f.bID)})
	if err != nil || len(reports) != 1 || reports[0].Name != "kernel-a" || reports[0].State != session.ObservedRunning {
		t.Fatalf("Observe = %+v, %v, want the report of kernel-a only", reports, err)
	}
	f.a.Kernel.FailNext(errors.New("unreachable"))
	if _, err := router.Observe(t.Context(), []session.KernelTarget{target("kernel-a", &f.aID)}); err == nil {
		t.Fatal("Observe succeeded although every environment failed")
	}
}

func TestNetworksAreRoutedByTheirEnvironment(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	idA := entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
	idDefault := entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
	if _, err := router.CreateNetwork(t.Context(), network.Request{ID: idA, EnvironmentID: &f.aID}); err != nil {
		t.Fatal(err)
	}
	if _, err := router.CreateNetwork(t.Context(), network.Request{ID: idDefault}); err != nil {
		t.Fatal(err)
	}
	nameA, nameDefault := idA.UUID().String(), idDefault.UUID().String()
	if f.a.Network.Creates(nameA) != 1 || f.def.Network.Creates(nameA) != 0 || f.def.Network.Creates(nameDefault) != 1 || f.a.Network.Creates(nameDefault) != 0 {
		t.Fatal("a network was created in a runtime other than the one of its environment")
	}
	reports, err := router.Observe(t.Context(), []network.Target{{Name: nameA, EnvironmentID: &f.aID}, {Name: nameDefault}})
	if err != nil || len(reports) != 2 {
		t.Fatalf("Observe = %+v, %v", reports, err)
	}
	for _, r := range reports {
		if r.State != network.ObservedCreated {
			t.Errorf("state of %s = %v, want created", r.Name, r.State)
		}
	}
	if err := router.PurgeNetwork(t.Context(), network.Target{Name: nameA, EnvironmentID: &f.aID}); err != nil {
		t.Fatal(err)
	}
	missing := newID()
	if _, err := router.CreateNetwork(t.Context(), network.Request{ID: idA, EnvironmentID: &missing}); err == nil {
		t.Fatal("a network of an unregistered environment was created")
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

func (b blockingEnvironment) Kernels() environment.KernelRuntime { return b.kernels }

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

// countingEnvironment counts the Close calls.
type countingEnvironment struct {
	*environment.FakeEnvironment
	closed *int
}

func (c countingEnvironment) Close() error {
	*c.closed++
	return nil
}

// countingFactory builds a countingEnvironment.
type countingFactory struct{ closed *int }

func (countingFactory) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

func (c countingFactory) Build(_ context.Context, reg executionenvironment.Registration) (environment.Environment, error) {
	return countingEnvironment{FakeEnvironment: environment.NewFakeEnvironment(reg.Name), closed: c.closed}, nil
}

func TestTheRegistryClosesAnEnvironmentThatIsReplacedOrRemoved(t *testing.T) {
	var closed int
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, environment.NewFakeEnvironment("default"), countingFactory{closed: &closed})
	if err != nil {
		t.Fatal(err)
	}
	id := newID()
	v1 := registration(id, "env", entity.ResourceGroupID{})
	v1.UpdatedAt = time.Unix(1, 0)
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{v1}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{v1}); err != nil || closed != 0 {
		t.Fatalf("an unchanged environment: closed = %d, %v, want 0", closed, err)
	}
	row := v1
	row.UpdatedAt = time.Unix(2, 0)
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{row}); err != nil || closed != 1 {
		t.Fatalf("a changed row: closed = %d, %v, want 1", closed, err)
	}
	cred := row
	cred.CredentialUpdatedAt = time.Unix(3, 0)
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{cred}); err != nil || closed != 2 {
		t.Fatalf("a changed credential: closed = %d, %v, want 2", closed, err)
	}
	if err := reg.Sync(t.Context(), nil); err != nil || closed != 3 {
		t.Fatalf("a removed environment: closed = %d, %v, want 3", closed, err)
	}
}

func TestTheRegistryKeepsNoCredentialMaterial(t *testing.T) {
	f := fakeRegistry(t, 1)
	reg := registration(f.aID, "env-a", f.groupID)
	reg.Credential = &executionenvironment.CredentialMaterial{Kind: "token", Secret: []byte("s3cr3t")}
	reg.UpdatedAt = time.Unix(5, 0)
	if err := f.reg.Sync(t.Context(), []executionenvironment.Registration{reg}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.reg.Lookup(f.aID)
	if got.Registration.Credential != nil {
		t.Fatal("the registry holds the credential material after the build")
	}
}

func TestAFakeEnvironmentNeedsAFactoryOfItsKind(t *testing.T) {
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, environment.NewFakeEnvironment("default"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(newID(), "env", entity.ResourceGroupID{})}); err == nil {
		t.Fatal("a fake environment was built with no fake factory")
	}
}

func TestWithNoDefaultAKernelOfNoEnvironmentFailsToStartAndIsLeftOutOfObserve(t *testing.T) {
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	id := newID()
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(id, "env-a", entity.ResourceGroupID{})}); err != nil {
		t.Fatal(err)
	}
	router := environment.NewSessionRouter(reg)
	if _, err := router.CreateKernel(t.Context(), request("k", nil)); !errors.Is(err, environment.ErrNoDefault) {
		t.Fatalf("CreateKernel with no environment = %v, want ErrNoDefault", err)
	}
	if err := router.TerminateKernel(t.Context(), target("k", nil)); !errors.Is(err, environment.ErrNoDefault) {
		t.Fatalf("TerminateKernel with no environment = %v, want ErrNoDefault", err)
	}
	if _, err := router.PrepareKernel(t.Context(), request("k", &id)); err != nil {
		t.Fatal(err)
	}
	reports, err := router.Observe(t.Context(), []session.KernelTarget{target("k", &id), target("orphan", nil)})
	if err != nil || len(reports) != 1 || reports[0].Name != "k" {
		t.Fatalf("Observe = %+v, %v, want only the kernel of the environment: the other is not absent", reports, err)
	}
	networks := environment.NewNetworkRouter(reg)
	if _, err := networks.CreateNetwork(t.Context(), network.Request{ID: entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))}); !errors.Is(err, environment.ErrNoDefault) {
		t.Fatalf("CreateNetwork with no environment = %v, want ErrNoDefault", err)
	}
	if reports, err := networks.Observe(t.Context(), []network.Target{{Name: "n"}}); err != nil || len(reports) != 0 {
		t.Fatalf("network Observe = %+v, %v, want nothing", reports, err)
	}
}

func TestAnEnvironmentThatIsNotSyncedIsLeftOutOfObserveWithoutAnError(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	start(t, router, "kernel-a", &f.aID)
	start(t, router, "kernel-b", &f.bID)
	f.a.SetSynced(false)

	reports, err := router.Observe(t.Context(), []session.KernelTarget{target("kernel-a", &f.aID), target("kernel-b", &f.bID)})
	if err != nil || len(reports) != 1 || reports[0].Name != "kernel-b" {
		t.Fatalf("Observe = %+v, %v, want the answer of the synced environment only", reports, err)
	}
	f.b.SetSynced(false)
	reports, err = router.Observe(t.Context(), []session.KernelTarget{target("kernel-a", &f.aID), target("kernel-b", &f.bID)})
	if err != nil || len(reports) != 0 {
		t.Fatalf("Observe with no synced environment = %+v, %v, want an empty answer and no error", reports, err)
	}
}
