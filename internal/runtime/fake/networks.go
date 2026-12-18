package fake

import (
	"context"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/network"
)

// Networks is the fake runtime of networks. Build it with NewNetworks.
type Networks struct {
	mu       sync.Mutex
	networks map[string]network.ObservedState
	creates  map[string]int
	reject   map[string]network.Reply
	failNext error
}

// NewNetworks returns an empty runtime.
func NewNetworks() *Networks {
	return &Networks{networks: map[string]network.ObservedState{}, creates: map[string]int{}, reject: map[string]network.Reply{}}
}

// CreateNetwork creates the network of the request, named by its id. A network that exists is
// left as it is.
func (n *Networks) CreateNetwork(_ context.Context, r network.Request) (network.Reply, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.takeFailure(); err != nil {
		return network.Reply{}, err
	}
	name := r.ID.UUID().String()
	n.creates[name]++
	if reply, ok := n.reject[name]; ok {
		return reply, nil
	}
	n.networks[name] = network.ObservedCreated
	return network.Reply{}, nil
}

// PurgeNetwork deletes the network of the name.
func (n *Networks) PurgeNetwork(_ context.Context, name string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.takeFailure(); err != nil {
		return err
	}
	delete(n.networks, name)
	return nil
}

// RepairNetwork creates the network when the runtime lacks it.
func (n *Networks) RepairNetwork(ctx context.Context, r network.Request) (network.Reply, error) {
	reports, err := n.Observe(ctx, []string{r.ID.UUID().String()})
	if err != nil {
		return network.Reply{}, err
	}
	if len(reports) == 1 && reports[0].State != network.ObservedAbsent {
		return network.Reply{}, nil
	}
	return n.CreateNetwork(ctx, r)
}

// Observe returns the report of each network of names.
func (n *Networks) Observe(_ context.Context, names []string) ([]network.Report, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.takeFailure(); err != nil {
		return nil, err
	}
	out := make([]network.Report, 0, len(names))
	for _, name := range names {
		state, ok := n.networks[name]
		if !ok {
			state = network.ObservedAbsent
		}
		out = append(out, network.Report{Name: name, State: state})
	}
	return out, nil
}

func (n *Networks) takeFailure() error {
	err := n.failNext
	n.failNext = nil
	return err
}

// FailNext makes the next call fail with err.
func (n *Networks) FailNext(err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failNext = err
}

// Creates returns the number of create requests the runtime got for the network name.
func (n *Networks) Creates(name string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.creates[name]
}

// Reject makes the requests for the network name answer with a rejection.
func (n *Networks) Reject(name, code, message string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.reject[name] = network.Reply{Rejected: true, Code: code, Message: message}
}

// TargetedNetworks is Networks as the Runtime of the network Machine, whose calls take a Target.
// The fake has one runtime, so it takes the name of the target.
type TargetedNetworks struct{ *Networks }

// NewTargetedNetworks returns an empty runtime.
func NewTargetedNetworks() TargetedNetworks { return TargetedNetworks{NewNetworks()} }

// Loaded reports true: the fake has one runtime and nothing to load.
func (n TargetedNetworks) Loaded() bool { return true }

// PurgeNetwork deletes the network of the target.
func (n TargetedNetworks) PurgeNetwork(ctx context.Context, t network.Target) error {
	return n.Networks.PurgeNetwork(ctx, t.Name)
}

// Observe returns the report of each network of targets.
func (n TargetedNetworks) Observe(ctx context.Context, targets []network.Target) ([]network.Report, error) {
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	return n.Networks.Observe(ctx, names)
}

// RepairNetwork creates the network again when the runtime lacks it.
func (n TargetedNetworks) RepairNetwork(ctx context.Context, r network.Request) (network.Reply, error) {
	reports, err := n.Networks.Observe(ctx, []string{r.ID.UUID().String()})
	if err != nil {
		return network.Reply{}, err
	}
	if len(reports) == 1 && reports[0].State != network.ObservedAbsent {
		return network.Reply{}, nil
	}
	return n.CreateNetwork(ctx, r)
}
