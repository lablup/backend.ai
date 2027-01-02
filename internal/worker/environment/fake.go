package environment

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/fake"
)

// FakeArchitecture and FakeVersion are the architecture and the version a fake node reports.
const (
	FakeArchitecture = "x86_64"
	FakeVersion      = "fake"
)

// FakeEnvironment is an Environment of the in-memory runtimes of `runtime/fake`, for tests and
// local runs. A test changes what the runtimes report with Kernel, Network, AppAddress and
// GatewayAuth, and the nodes with SetNodes, and reads what LabelNode marked with NodeLabels.
type FakeEnvironment struct {
	// Kernel is the fake runtime of the kernels.
	Kernel *fake.Kernels
	// Network is the fake runtime of the networks.
	Network *fake.Networks
	// AppAddress is the fake runtime of the app addresses, on the kernels of Kernel.
	AppAddress *fake.AppAddresses
	// GatewayAuth is the fake runtime of the Gateway authentication, on the routes of AppAddress.
	GatewayAuth *fake.GatewayAuths

	mu       sync.Mutex
	groups   ReplicaGroupRuntime
	places   executionenvironment.Capabilities
	name     string
	unsynced bool
	nodes    []agent.Report
	fail     error
	labels   map[entity.AgentID]agent.NodeLabels
	failMark error
}

// NewFakeEnvironment returns a fake environment of the name, which has one node named `local`
// with no capacity.
func NewFakeEnvironment(name string) *FakeEnvironment {
	kernels := fake.NewKernels()
	apps := fake.NewAppAddresses(kernels)
	e := &FakeEnvironment{
		Kernel: kernels, Network: fake.NewNetworks(), AppAddress: apps, GatewayAuth: fake.NewGatewayAuths(apps), name: name,
	}
	e.nodes = []agent.Report{{
		Name: executionenvironment.ClusterAgentName(name, "local"), Status: agent.StatusAlive,
		Architecture: FakeArchitecture, Version: FakeVersion,
	}}
	return e
}

// Kernels returns the fake runtime of the kernels.
func (e *FakeEnvironment) Kernels() KernelRuntime { return e.Kernel }

// ReplicaGroups returns the runtime of SetReplicaGroups, the fake one without it.
func (e *FakeEnvironment) ReplicaGroups() ReplicaGroupRuntime {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.groups != nil {
		return e.groups
	}
	return fake.NewReplicaGroups()
}

// Capabilities are those of SetReplicaGroups; without it the fake environment supports none.
func (e *FakeEnvironment) Capabilities() executionenvironment.Capabilities {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.places
}

// SetReplicaGroups makes the environment run replica groups with groups and report
// capabilities.
func (e *FakeEnvironment) SetReplicaGroups(groups ReplicaGroupRuntime, capabilities executionenvironment.Capabilities) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.groups, e.places = groups, capabilities
}

// Networks returns the fake runtime of the networks.
func (e *FakeEnvironment) Networks() NetworkRuntime { return e.Network }

// AppAddresses returns the fake runtime of the app addresses.
func (e *FakeEnvironment) AppAddresses() AppAddressRuntime { return e.AppAddress }

// Addresses returns the fake runtime of the app addresses with the endpoint and the route apart,
// on the objects of AppAddress.
func (e *FakeEnvironment) Addresses() AddressRuntime {
	return fakeAddresses{AppAddresses: e.AppAddress, synced: e.Synced}
}

// fakeAddresses holds back an observation while the environment is not synced.
type fakeAddresses struct {
	*fake.AppAddresses
	synced func() bool
}

func (a fakeAddresses) ObserveRoutes(ctx context.Context, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	if !a.synced() {
		return nil, errors.New("the fake environment is not synced")
	}
	return a.AppAddresses.ObserveRoutes(ctx, routes)
}

// GatewayAuths returns the fake runtime of the Gateway authentication.
func (e *FakeEnvironment) GatewayAuths() GatewayAuthRuntime { return e.GatewayAuth }

// Close releases nothing: the runtimes live in memory.
func (e *FakeEnvironment) Close() error { return nil }

// Nodes returns the nodes set with SetNodes, observed now.
func (e *FakeEnvironment) Nodes(context.Context) ([]agent.Report, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.fail != nil {
		err := e.fail
		e.fail = nil
		return nil, err
	}
	out := make([]agent.Report, len(e.nodes))
	now := time.Now()
	for i, n := range e.nodes {
		n.ObservedAt = now
		out[i] = n
	}
	return out, nil
}

// LabelNode records the labels of the node of the agent, or fails with the error of
// FailLabelNode.
func (e *FakeEnvironment) LabelNode(_ context.Context, labels agent.NodeLabels) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failMark != nil {
		return e.failMark
	}
	if e.labels == nil {
		e.labels = map[entity.AgentID]agent.NodeLabels{}
	}
	e.labels[labels.AgentID] = labels
	return nil
}

// NodeLabels returns what LabelNode recorded for each agent.
func (e *FakeEnvironment) NodeLabels() map[entity.AgentID]agent.NodeLabels {
	e.mu.Lock()
	defer e.mu.Unlock()
	return maps.Clone(e.labels)
}

// FailLabelNode makes every call of LabelNode fail with err, until it is set to nil.
func (e *FakeEnvironment) FailLabelNode(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.failMark = err
}

// SetNodes replaces the nodes the environment reports. A node is named with
// executionenvironment.ClusterAgentName.
func (e *FakeEnvironment) SetNodes(nodes ...agent.Report) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nodes = nodes
}

// FailNodes makes the next call of Nodes fail with err.
func (e *FakeEnvironment) FailNodes(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fail = err
}

// Routine returns a routine that runs until its context ends: the cache of a fake environment is
// its memory.
func (e *FakeEnvironment) Routine() routine.Routine { return idle{} }

// Synced reports whether the environment can answer; SetSynced(false) starts the phase before
// the first listing of a cluster.
func (e *FakeEnvironment) Synced() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.unsynced
}

// SetSynced sets whether the environment is synced.
func (e *FakeEnvironment) SetSynced(synced bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.unsynced = !synced
}

type idle struct{}

func (idle) Name() string { return "fake environment" }

func (idle) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

// FakeFactory builds a FakeEnvironment for an environment of the kind fake.
type FakeFactory struct{}

// Kind is the fake kind.
func (FakeFactory) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

// Build returns a new FakeEnvironment named by the registration.
func (FakeFactory) Build(_ context.Context, reg executionenvironment.Registration) (Environment, error) {
	return NewFakeEnvironment(reg.Name), nil
}
