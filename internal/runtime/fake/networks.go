package fake

import (
	"context"
	"errors"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/network"
)

// ErrNetworksNotSynced is the error of Observe while the runtime is not synced.
var ErrNetworksNotSynced = errors.New("the fake runtime of networks is not synced")

// Networks is the fake runtime of networks. Build it with NewNetworks.
type Networks struct {
	mu       sync.Mutex
	networks map[string]network.Request
	writes   map[string]int
	reject   map[string]network.Reply
	unsynced bool
	failNext error
}

// NewNetworks returns an empty runtime.
func NewNetworks() *Networks {
	return &Networks{networks: map[string]network.Request{}, writes: map[string]int{}, reject: map[string]network.Reply{}}
}

// Apply holds the request as the network named by its id. A network held as the request says is
// left as it is.
func (n *Networks) Apply(_ context.Context, r network.Request) (network.Reply, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.takeFailure(); err != nil {
		return network.Reply{}, err
	}
	name := r.ID.UUID().String()
	if held, ok := n.networks[name]; ok && held == r {
		return network.Reply{}, nil
	}
	n.writes[name]++
	if reply, ok := n.reject[name]; ok {
		return reply, nil
	}
	n.networks[name] = r
	return network.Reply{}, nil
}

// Delete deletes the network of the name.
func (n *Networks) Delete(_ context.Context, name string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.takeFailure(); err != nil {
		return err
	}
	delete(n.networks, name)
	return nil
}

// Observe returns the report of each network of names.
func (n *Networks) Observe(_ context.Context, names []string) ([]network.Report, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.takeFailure(); err != nil {
		return nil, err
	}
	if n.unsynced {
		return nil, ErrNetworksNotSynced
	}
	out := make([]network.Report, 0, len(names))
	for _, name := range names {
		state := network.ObservedAbsent
		if _, ok := n.networks[name]; ok {
			state = network.ObservedCreated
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

// SetSynced sets whether Observe answers.
func (n *Networks) SetSynced(synced bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.unsynced = !synced
}

// Held returns the request the runtime holds for the network name.
func (n *Networks) Held(name string) (network.Request, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	r, ok := n.networks[name]
	return r, ok
}

// Change replaces what the runtime holds for the network of r, as a change made outside it.
func (n *Networks) Change(r network.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.networks[r.ID.UUID().String()] = r
}

// Writes returns the number of Apply calls for the network name that had something to write, the
// rejected ones included.
func (n *Networks) Writes(name string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.writes[name]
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

// Delete deletes the network of the target.
func (n TargetedNetworks) Delete(ctx context.Context, t network.Target) error {
	return n.Networks.Delete(ctx, t.Name)
}

// Observe returns the report of each network of targets.
func (n TargetedNetworks) Observe(ctx context.Context, targets []network.Target) ([]network.Report, error) {
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	return n.Networks.Observe(ctx, names)
}

// Reapply applies the network again.
func (n TargetedNetworks) Reapply(ctx context.Context, r network.Request) (network.Reply, error) {
	return n.Apply(ctx, r)
}
