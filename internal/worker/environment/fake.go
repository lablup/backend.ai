package environment

import (
	"context"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	networkmachine "github.com/lablup/backend.ai/internal/worker/machines/network"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

// FakeArchitecture and FakeVersion are the architecture and the version a fake node reports.
const (
	FakeArchitecture = "x86_64"
	FakeVersion      = "fake"
)

// FakeEnvironment is an Environment of the in-memory runtimes of `runtime/fake`, for tests and
// local runs. A test changes what the runtimes report with Kernel and Network, and the nodes
// with SetNodes.
type FakeEnvironment struct {
	// Kernel is the fake runtime of the kernels.
	Kernel *fake.Kernels
	// Network is the fake runtime of the networks.
	Network *fake.Networks

	mu    sync.Mutex
	name  string
	nodes []agent.Report
	fail  error
}

// NewFakeEnvironment returns a fake environment of the name, which has one node named `local`
// with no capacity.
func NewFakeEnvironment(name string) *FakeEnvironment {
	e := &FakeEnvironment{Kernel: fake.NewKernels(), Network: fake.NewNetworks(), name: name}
	e.nodes = []agent.Report{{
		Name: executionenvironment.ClusterAgentName(name, "local"), Status: agent.StatusAlive,
		Architecture: FakeArchitecture, Version: FakeVersion,
	}}
	return e
}

// Kernels returns the fake runtime of the kernels.
func (e *FakeEnvironment) Kernels() sessionmachine.Runtime { return e.Kernel }

// Networks returns the fake runtime of the networks.
func (e *FakeEnvironment) Networks() networkmachine.Runtime { return e.Network }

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

// FakeFactory builds a FakeEnvironment for an environment of the kind fake.
type FakeFactory struct{}

// Kind is the fake kind.
func (FakeFactory) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

// Build returns a new FakeEnvironment named by the registration.
func (FakeFactory) Build(_ context.Context, reg executionenvironment.Registration) (Environment, error) {
	return NewFakeEnvironment(reg.Name), nil
}
