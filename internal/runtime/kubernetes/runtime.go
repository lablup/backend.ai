package kubernetes

import (
	"context"
	"errors"

	"k8s.io/client-go/kubernetes"

	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
)

// Runtime is the runtime of one cluster. Build it with New.
type Runtime struct {
	opts   Options
	client kubernetes.Interface
	limit  limiter
	cache  *cache
}

// New returns the runtime of the cluster of the options. It makes no request: the cache fills
// when the routine of Routine runs.
func New(_ context.Context, o Options) (*Runtime, error) {
	o, err := o.withDefaults()
	if err != nil {
		return nil, err
	}
	client := o.Client
	if client == nil {
		client, err = newClient(o)
		if err != nil {
			return nil, err
		}
	}
	return &Runtime{opts: o, client: client, limit: newLimiter(o.ConcurrencyLimit), cache: newCache(client, o)}, nil
}

// Kernels is the runtime of the session Machine.
func (r *Runtime) Kernels() *Kernels { return &Kernels{rt: r} }

// Networks is the runtime of the network Machine.
func (r *Runtime) Networks() *Networks { return &Networks{rt: r} }

// Routine returns the routine that watches the cluster and fills the cache. Run it in a
// routine.Group for as long as the runtime is used; it returns when its context ends.
func (r *Runtime) Routine() routine.Routine { return watcher{c: r.cache} }

// Synced reports whether the cache has listed the cluster, so that Observe answers.
func (r *Runtime) Synced() bool { return r.cache.synced.Load() }

// Ready is closed when the cache has listed the cluster for the first time.
func (r *Runtime) Ready() <-chan struct{} { return r.cache.ready }

// Observations is every observation the cache holds of the managed objects.
type Observations struct {
	Kernels  []session.KernelReport
	Networks []network.Report
}

// Observations returns the observation of every kernel and network the cache knows. It fails
// with an error to retry before the cache is synchronized.
func (r *Runtime) Observations(ctx context.Context) (Observations, error) {
	if !r.Synced() {
		return Observations{}, ErrNotSynced
	}
	kernels, err := r.kernelReports(ctx, r.cache.kernelNames())
	if err != nil {
		return Observations{}, err
	}
	return Observations{Kernels: kernels, Networks: r.networkReports(r.cache.networkNames())}, nil
}

// ErrNotSynced is the error of a read before the cache has listed the cluster; it is retried.
var ErrNotSynced = errors.New("the kubernetes cache is not synchronized yet")
