package environment_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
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
	return executionenvironment.Registration{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: id, Name: name, Kind: executionenvironment.KindFake}, ClusterGroupID: &group}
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

func TestTheHealthOfTheKernelsIsReadFromTheEnvironmentsThatAnswer(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewSessionRouter(f.reg)
	checked := func(name string, env *entity.ExecutionEnvironmentID) {
		r := request(name, env)
		r.HealthCheck = &session.HealthCheck{Port: 8000}
		if _, err := router.CreateKernel(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	checked("kernel-a", &f.aID)
	checked("kernel-b", &f.bID)
	start(t, router, "kernel-unchecked", &f.aID)
	targets := []session.KernelTarget{target("kernel-a", &f.aID), target("kernel-b", &f.bID), target("kernel-unchecked", &f.aID)}

	reports, err := router.ObserveHealth(t.Context(), targets)
	if err != nil || len(reports) != 2 {
		t.Fatalf("ObserveHealth = %+v, %v, want the two kernels with a health check", reports, err)
	}
	f.b.Kernel.FailNext(errors.New("unreachable"))
	reports, err = router.ObserveHealth(t.Context(), targets)
	if err != nil || len(reports) != 1 || reports[0].Name != "kernel-a" || reports[0].Health != session.KernelUnhealthy {
		t.Fatalf("ObserveHealth = %+v, %v, want the report of kernel-a only", reports, err)
	}
}

func newNetworkID() entity.NetworkID {
	return entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
}

func observedOf(t *testing.T, router *environment.NetworkRouter, name string) network.ObservedState {
	t.Helper()
	reports, err := router.Observe(t.Context(), []network.Target{{Name: name}})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) == 0 {
		return ""
	}
	return reports[0].State
}

func TestANetworkIsCreatedInEveryEnvironmentAndTheDefaultAndPurgedFromThem(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	id := newNetworkID()
	name := id.UUID().String()
	if _, err := router.Apply(t.Context(), network.Request{ID: id}); err != nil {
		t.Fatal(err)
	}
	for label, env := range map[string]*environment.FakeEnvironment{"a": f.a, "b": f.b, "default": f.def} {
		if got := env.Network.Writes(name); got != 1 {
			t.Errorf("creates in %s = %d, want 1", label, got)
		}
	}
	if got := observedOf(t, router, name); got != network.ObservedCreated {
		t.Fatalf("state = %q, want created", got)
	}
	if err := router.Delete(t.Context(), network.Target{Name: name}); err != nil {
		t.Fatal(err)
	}
	if got := observedOf(t, router, name); got != network.ObservedAbsent {
		t.Fatalf("state after the purge = %q, want absent", got)
	}
}

func TestACreateThatFailsInOneEnvironmentStillCreatesInTheOthersAndIsRetriedAlone(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	id := newNetworkID()
	name := id.UUID().String()
	f.b.Network.FailNext(errors.New("unreachable"))
	if _, err := router.Apply(t.Context(), network.Request{ID: id}); err == nil {
		t.Fatal("a create that failed in one environment succeeded")
	}
	if f.a.Network.Writes(name) != 1 || f.def.Network.Writes(name) != 1 {
		t.Fatal("the other environments were not asked")
	}
	if got := observedOf(t, router, name); got != network.ObservedPartial {
		t.Fatalf("state = %q, want partial: one environment has no network", got)
	}
	if _, err := router.Apply(t.Context(), network.Request{ID: id}); err != nil {
		t.Fatal(err)
	}
	if got := observedOf(t, router, name); got != network.ObservedCreated {
		t.Fatalf("state after the retry = %q, want created", got)
	}
}

func TestARejectionOfOneEnvironmentIsTheReply(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	id := newNetworkID()
	f.a.Network.Reject(id.UUID().String(), "bad_driver", "no such driver")
	reply, err := router.Apply(t.Context(), network.Request{ID: id})
	if err != nil || !reply.Rejected || reply.Code != "bad_driver" {
		t.Fatalf("reply = %+v, %v, want the rejection", reply, err)
	}
}

func TestAnEnvironmentThatCannotAnswerDoesNotBlockReadyAndBlocksTheDeletion(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	id := newNetworkID()
	name := id.UUID().String()
	if _, err := router.Apply(t.Context(), network.Request{ID: id}); err != nil {
		t.Fatal(err)
	}
	f.a.SetSynced(false)
	if got := observedOf(t, router, name); got != network.ObservedCreated {
		t.Fatalf("state with an environment not synced = %q, want created: the repair covers it later", got)
	}
	if err := router.Delete(t.Context(), network.Target{Name: name}); err != nil {
		t.Fatal(err)
	}
	if got := observedOf(t, router, name); got != network.ObservedPartial {
		t.Fatalf("state after a purge with an environment not synced = %q, want partial: it must not read as deleted", got)
	}
}

func TestAPurgeIsNotBlockedByAnEnvironmentThatIsNotBuilt(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	id := newNetworkID()
	name := id.UUID().String()
	if _, err := router.Apply(t.Context(), network.Request{ID: id}); err != nil {
		t.Fatal(err)
	}
	if err := f.reg.Sync(t.Context(), []executionenvironment.Registration{registration(f.aID, "env-a", f.groupID)}); err != nil {
		t.Fatal(err)
	}
	if err := router.Delete(t.Context(), network.Target{Name: name}); err != nil {
		t.Fatal(err)
	}
	if got := observedOf(t, router, name); got != network.ObservedAbsent {
		t.Fatalf("state = %q, want absent: the removed environment does not block", got)
	}
}

func TestWithNoEnvironmentAndNoDefaultACreateWaitsAndAPurgeIsDone(t *testing.T) {
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	router := environment.NewNetworkRouter(reg)
	id := newNetworkID()
	if _, err := router.Apply(t.Context(), network.Request{ID: id}); !errors.Is(err, environment.ErrNoEnvironment) {
		t.Fatalf("Apply = %v, want ErrNoEnvironment", err)
	}
	if err := router.Delete(t.Context(), network.Target{Name: id.UUID().String()}); err != nil {
		t.Fatal(err)
	}
	if got := observedOf(t, router, id.UUID().String()); got != network.ObservedAbsent {
		t.Fatalf("state = %q, want absent", got)
	}
}

func TestAnUnsyncedEnvironmentWarnsAfterTheThreshold(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(prev)

	f := fakeRegistry(t, 4)
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2, UnsyncedWarnAfter: time.Nanosecond}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(f.aID, "env-a", f.groupID)}); err != nil {
		t.Fatal(err)
	}
	found, _ := reg.Lookup(f.aID)
	found.Env.(*environment.FakeEnvironment).SetSynced(false)
	router := environment.NewSessionRouter(reg)
	targets := []session.KernelTarget{target("k", &f.aID)}
	for range 2 {
		if _, err := router.Observe(t.Context(), targets); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(logs.String(), "stayed unsynced") {
		t.Fatalf("no warning in the log: %q", logs.String())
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
	if err := reg.Sync(t.Context(), nil); err != nil {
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
	ended := target("k", nil)
	ended.Ended, ended.Run = true, &entity.SessionRun{}
	if err := router.TerminateKernel(t.Context(), ended); err != nil {
		t.Fatalf("TerminateKernel of an ended kernel with no environment and no default runtime = %v, want success: nothing to delete", err)
	}
	if err := router.ReleaseSession(t.Context(), ended); err != nil {
		t.Fatalf("ReleaseSession with no environment and no default runtime = %v, want success: nothing to release", err)
	}
	missing := newID()
	ended.EnvironmentID = &missing
	if err := router.TerminateKernel(t.Context(), ended); err == nil {
		t.Fatal("TerminateKernel in an environment that is not registered succeeded, want an error to retry")
	}
	if err := router.ReleaseSession(t.Context(), ended); err == nil {
		t.Fatal("ReleaseSession in an environment that is not registered succeeded, want an error to retry")
	}
	if _, err := router.PrepareKernel(t.Context(), request("k", &id)); err != nil {
		t.Fatal(err)
	}
	reports, err := router.Observe(t.Context(), []session.KernelTarget{target("k", &id), target("orphan", nil)})
	if err != nil || len(reports) != 1 || reports[0].Name != "k" {
		t.Fatalf("Observe = %+v, %v, want only the kernel of the environment: the other is not absent", reports, err)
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

func TestBeforeTheFirstLoadNothingIsAnsweredAndNothingIsAbsentOrDeleted(t *testing.T) {
	def := environment.NewFakeEnvironment("default")
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, def, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	networks := environment.NewNetworkRouter(reg)
	kernels := environment.NewSessionRouter(reg)
	id := newNetworkID()
	name := id.UUID().String()
	if err := networks.Delete(t.Context(), network.Target{Name: name}); !errors.Is(err, environment.ErrNotLoaded) {
		t.Fatalf("Delete before the first load = %v, want ErrNotLoaded", err)
	}
	if _, err := networks.Apply(t.Context(), network.Request{ID: id}); !errors.Is(err, environment.ErrNotLoaded) {
		t.Fatalf("Apply before the first load = %v, want ErrNotLoaded", err)
	}
	if _, err := networks.Reapply(t.Context(), network.Request{ID: id}); !errors.Is(err, environment.ErrNotLoaded) {
		t.Fatalf("Reapply before the first load = %v, want ErrNotLoaded", err)
	}
	if reports, err := networks.Observe(t.Context(), []network.Target{{Name: name}}); err != nil || len(reports) != 0 {
		t.Fatalf("network Observe before the first load = %+v, %v, want no report: not absent", reports, err)
	}
	if _, err := kernels.CreateKernel(t.Context(), request("k", nil)); !errors.Is(err, environment.ErrNotLoaded) {
		t.Fatalf("CreateKernel before the first load = %v, want ErrNotLoaded", err)
	}
	if err := kernels.TerminateKernel(t.Context(), target("k", nil)); !errors.Is(err, environment.ErrNotLoaded) {
		t.Fatalf("TerminateKernel before the first load = %v, want ErrNotLoaded", err)
	}
	if reports, err := kernels.Observe(t.Context(), []session.KernelTarget{target("k", nil)}); err != nil || len(reports) != 0 {
		t.Fatalf("kernel Observe before the first load = %+v, %v, want no report: not absent", reports, err)
	}
	if def.Network.Writes(name) != 0 {
		t.Fatal("a runtime was asked before the first load")
	}
}

// failingSource lists the environments until failing is set.
type failingSource struct {
	regs    []executionenvironment.Registration
	failing bool
}

func (s *failingSource) List(context.Context) ([]executionenvironment.Registration, error) {
	if s.failing {
		return nil, errors.New("database unreachable")
	}
	return s.regs, nil
}

func TestAFailedLoadKeepsTheLastLoadedSetAndTheFirstFailedLoadAnswersNothing(t *testing.T) {
	f := fakeRegistry(t, 4)
	src := &failingSource{failing: true, regs: []executionenvironment.Registration{registration(f.aID, "env-a", f.groupID)}}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	syncer, err := environment.NewSyncer(src, reg, stepClock{}, environment.SyncOptions{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	router := environment.NewNetworkRouter(reg)
	name := newNetworkID().UUID().String()
	if err := syncer.Sync(t.Context()); err == nil {
		t.Fatal("a failed load was not reported")
	}
	if err := router.Delete(t.Context(), network.Target{Name: name}); !errors.Is(err, environment.ErrNotLoaded) {
		t.Fatalf("Delete after a failed first load = %v, want ErrNotLoaded", err)
	}
	src.failing = false
	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	src.failing = true
	if err := syncer.Sync(t.Context()); err == nil {
		t.Fatal("a failed load was not reported")
	}
	if _, ok := reg.Lookup(f.aID); !ok {
		t.Fatal("a failed load dropped the last loaded set")
	}
}

func TestAnUnavailableOrUnbuiltEnvironmentIsAPlaceholderThatBlocksAPurgeButNotAReady(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewNetworkRouter(f.reg)
	id := newNetworkID()
	name := id.UUID().String()
	broken := newID()
	bad := registration(broken, "env-broken", f.groupID)
	bad.Unavailable = "decrypt failed"
	regs := []executionenvironment.Registration{registration(f.aID, "env-a", f.groupID), registration(f.bID, "env-b", f.groupID), bad}
	if err := f.reg.Sync(t.Context(), regs); err == nil {
		t.Fatal("an unavailable environment was not reported")
	}
	if _, ok := f.reg.Lookup(broken); ok {
		t.Fatal("a placeholder was returned as a built environment")
	}
	if ids := f.reg.IDs(); len(ids) != 2 {
		t.Fatalf("IDs = %v, want the two built environments", ids)
	}
	if _, err := router.Apply(t.Context(), network.Request{ID: id}); err != nil {
		t.Fatalf("create with a placeholder: %v, want the built environments to take it", err)
	}
	if got := observedOf(t, router, name); got != network.ObservedCreated {
		t.Fatalf("state = %q, want created: a placeholder does not block ready", got)
	}
	if err := router.Delete(t.Context(), network.Target{Name: name}); err == nil {
		t.Fatal("a purge was completed while a registered environment is not built")
	}
	if got := observedOf(t, router, name); got == network.ObservedAbsent {
		t.Fatal("the network is read as absent while a registered environment did not answer")
	}
	if _, err := environment.NewSessionRouter(f.reg).CreateKernel(t.Context(), request("k", &broken)); err == nil {
		t.Fatal("a kernel was sent to a placeholder")
	}
	regs[2].Unavailable = ""
	if err := f.reg.Sync(t.Context(), regs); err != nil {
		t.Fatalf("the placeholder is built at the next sync: %v", err)
	}
	if _, ok := f.reg.Lookup(broken); !ok {
		t.Fatal("the placeholder was not built when it became available")
	}
}

func TestWithOnlyPlaceholdersACreateWaits(t *testing.T) {
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	bad := registration(newID(), "env-broken", entity.ResourceGroupID{})
	bad.Unavailable = "decrypt failed"
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{bad}); err == nil {
		t.Fatal("an unavailable environment was not reported")
	}
	router := environment.NewNetworkRouter(reg)
	if _, err := router.Apply(t.Context(), network.Request{ID: newNetworkID()}); !errors.Is(err, environment.ErrNoEnvironment) {
		t.Fatalf("create = %v, want ErrNoEnvironment", err)
	}
}

func TestAppAddressesReachOnlyTheRuntimeOfTheirEnvironment(t *testing.T) {
	f := fakeRegistry(t, 4)
	a, ok := f.reg.Lookup(f.aID)
	if !ok {
		t.Fatal("env-a is not registered")
	}
	backend := appaddress.Backend{ID: entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))}
	address := appaddress.Address{
		Frontend: entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7())),
		Gateway:  appaddress.Gateway{Name: "apps", Port: 443}, Hostname: "model.apps.example.com",
		Backend: backend.ID, Backends: []appaddress.Backend{backend},
		Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
	}
	for _, endpoint := range address.Endpoints() {
		if reply, err := a.Env.Addresses().ApplyEndpoint(t.Context(), endpoint); err != nil || reply.Rejected {
			t.Fatalf("ApplyEndpoint = %+v, %v", reply, err)
		}
	}
	if reply, err := a.Env.Addresses().ApplyRoute(t.Context(), address.Route()); err != nil || reply.Rejected {
		t.Fatalf("ApplyRoute = %+v, %v", reply, err)
	}
	if _, ok := f.a.AppAddress.Address(address.Frontend); !ok {
		t.Error("env-a has no route")
	}
	for name, other := range map[string]*environment.FakeEnvironment{"env-b": f.b, "default": f.def} {
		if _, ok := other.AppAddress.Address(address.Frontend); ok {
			t.Errorf("%s has the route", name)
		}
	}
}

func appAddress() appaddress.Address {
	backend := entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))
	return appaddress.Address{
		Frontend: entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7())),
		Gateway:  appaddress.Gateway{Name: "apps", Port: 443}, Hostname: "model.apps.example.com",
		Backend: backend, Backends: []appaddress.Backend{{ID: backend}},
		Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
	}
}

// writeAddress applies the endpoints of the address and then its route through the router.
func writeAddress(ctx context.Context, router *environment.AppAddressRouter, env *entity.ExecutionEnvironmentID, address appaddress.Address) (appaddress.Reply, error) {
	for _, endpoint := range address.Endpoints() {
		if reply, err := router.ApplyEndpoint(ctx, env, endpoint); err != nil || reply.Rejected {
			return reply, err
		}
	}
	return router.ApplyRoute(ctx, env, address.Route())
}

func TestAppAddressCallsReachOnlyTheRuntimeOfTheirEnvironment(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewAppAddressRouter(f.reg)
	main := request("kernel-a", &f.aID)
	main.ClusterRole = session.MainRole
	if _, err := environment.NewSessionRouter(f.reg).CreateKernel(t.Context(), main); err != nil {
		t.Fatal(err)
	}
	address := appAddress()
	written := func(e *environment.FakeEnvironment) bool {
		_, ok := e.AppAddress.Address(address.Frontend)
		return ok
	}

	if reply, err := writeAddress(t.Context(), router, &f.aID, address); err != nil || reply.Rejected {
		t.Fatalf("apply = %+v, %v", reply, err)
	}
	if !written(f.a) || written(f.b) || written(f.def) {
		t.Fatal("the address is not written in its environment alone")
	}
	if err := f.a.AppAddress.SetStatus(address.Frontend, appaddress.Status{State: appaddress.StateApplied}); err != nil {
		t.Fatal(err)
	}
	key := appaddress.RouteKey{Frontend: address.Frontend}
	if reports, err := router.ObserveRoutes(t.Context(), &f.aID, []appaddress.RouteKey{key}); err != nil || reports[0].State != appaddress.RouteApplied {
		t.Fatalf("observe = %+v, %v", reports, err)
	}
	replica := appaddress.Replica{Kernel: "kernel-a", Group: address.Groups[0].ID, Receiving: true}
	if reply, err := router.LabelReplica(t.Context(), &f.aID, replica); err != nil || reply.Rejected {
		t.Fatalf("label = %+v, %v", reply, err)
	}
	if got, ok := f.a.AppAddress.Replica("kernel-a"); !ok || got != replica {
		t.Fatalf("labels = %+v, %v", got, ok)
	}
	if err := router.DeleteRoute(t.Context(), &f.aID, key); err != nil || written(f.a) {
		t.Fatalf("delete the route = %v", err)
	}
	if err := router.DeleteEndpoint(t.Context(), &f.aID, address.Endpoints()[0].Target); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.a.AppAddress.Service(address.Groups[0]); ok {
		t.Fatal("the Service is left")
	}

	if _, err := writeAddress(t.Context(), router, nil, address); err != nil {
		t.Fatal(err)
	}
	if !written(f.def) || written(f.a) || written(f.b) {
		t.Fatal("an address of no environment is not written in the default one alone")
	}
}

func TestAnAppAddressCallOfAnUnregisteredEnvironmentFails(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewAppAddressRouter(f.reg)
	missing, address := newID(), appAddress()
	if _, err := writeAddress(t.Context(), router, &missing, address); err == nil {
		t.Error("apply succeeded")
	}
	if err := router.DeleteRoute(t.Context(), &missing, appaddress.RouteKey{Frontend: address.Frontend}); err == nil {
		t.Error("delete succeeded")
	}
	if _, ok := f.def.AppAddress.Address(address.Frontend); ok {
		t.Error("the default runtime has the address")
	}
}

func TestTheRoutesOfAnUnsyncedEnvironmentAreNotObservable(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewAppAddressRouter(f.reg)
	f.a.SetSynced(false)
	missing := newID()
	if router.Synced(&f.aID) || !router.Synced(nil) || !router.Synced(&missing) {
		t.Fatalf("synced = %t, %t, %t", router.Synced(&f.aID), router.Synced(nil), router.Synced(&missing))
	}
}
