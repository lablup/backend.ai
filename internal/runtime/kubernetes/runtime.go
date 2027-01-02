package kubernetes

import (
	"context"
	"errors"
	"sync/atomic"

	"k8s.io/client-go/kubernetes"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
)

// Runtime is the runtime of one cluster. Build it with New.
type Runtime struct {
	opts   Options
	client kubernetes.Interface
	limit  limiter
	// execLimit bounds the execs, apart from limit.
	execLimit limiter
	// exec is nil for a runtime of Options.Client, which has no connection to make one with.
	exec  *podExec
	cache *cache
	// seeded is set once the policies of the networks and of the sessions that exist were made
	// before the deny policy, so a cache that lags behind a create does not repeat them. It
	// assumes that the deny policy is deleted only by an operator: then only the deny policy is
	// made again, and the other policies, which nothing deletes but the runtime, are still there.
	seeded atomic.Bool
}

// New returns the runtime of the cluster of the options. It makes no request: the cache fills
// when the routine of Routine runs, and the context is the one of the caller that builds it.
func New(_ context.Context, o Options) (*Runtime, error) {
	o, err := o.withDefaults()
	if err != nil {
		return nil, err
	}
	client := o.Client
	var exec *podExec
	if client == nil {
		if client, err = newClient(o); err != nil {
			return nil, err
		}
		exec = &podExec{config: restConfig(o), client: client.CoreV1().RESTClient()}
		if o.MetadataClient, err = newMetadataClient(o); err != nil {
			return nil, err
		}
		if o.DynamicClient == nil {
			if o.DynamicClient, err = newDynamicClient(o); err != nil {
				return nil, err
			}
		}
	}
	rt := &Runtime{opts: o, client: client, limit: newLimiter(o.ConcurrencyLimit), cache: newCache(client, o)}
	rt.exec, rt.execLimit = exec, newLimiter(o.ExecConcurrency)
	return rt, nil
}

// Kernels is the runtime of the session Machine.
func (r *Runtime) Kernels() *Kernels { return &Kernels{rt: r} }

// Networks is the runtime of the network Machine.
func (r *Runtime) Networks() *Networks { return &Networks{rt: r} }

// Routine returns the routine that watches the cluster and fills the cache. It only reads the
// cluster, so every worker may run it. Run it in a routine.Group for as long as the runtime is
// used; it returns when its context ends.
func (r *Runtime) Routine() routine.Routine { return watcher{c: r.cache} }

// Maintenance returns the routine that keeps the objects of the runtime that no call of a
// Machine does: the pull Secrets and the NetworkPolicies. It writes to the cluster, so one
// worker runs it. It waits for the cache, which Routine fills, and returns when its context ends.
func (r *Runtime) Maintenance() routine.Routine { return maintenance{r: r} }

// Notify makes the watch routine call changed with the target, a kernel or a network, of each
// change of an object that an Observe reads, and resynced each time it has listed the cluster.
// The changes of that list are not told one by one, and an update that leaves the report as it
// was is not told. Both functions return at once. Call it before the routine runs.
func (r *Runtime) Notify(changed func(entity.RuntimeID), resynced func()) {
	r.cache.listener.Store(&listener{changed: changed, resynced: resynced})
}

// Synced reports whether the cache has listed the cluster, so that Observe answers.
func (r *Runtime) Synced() bool { return r.cache.cur.Load() != nil }

// Ready returns a channel that is closed when the current run of the watch routine has listed
// the cluster. After the routine stops and runs again, Ready returns the channel of the new run.
func (r *Runtime) Ready() <-chan struct{} { return r.cache.readyChan() }

// Observations is every observation the cache holds of the managed objects.
type Observations struct {
	Kernels  []session.KernelReport
	Networks []network.Report
}

// Observations returns the observation of every kernel and network the cache knows. It fails
// with an error to retry before the cache is synchronized.
func (r *Runtime) Observations(ctx context.Context) (Observations, error) {
	l, err := r.cache.view()
	if err != nil {
		return Observations{}, err
	}
	kernelNames, err := l.kernelNames(r.cache.ns)
	if err != nil {
		return Observations{}, err
	}
	networkNames, err := l.networkNames(r.cache.ns)
	if err != nil {
		return Observations{}, err
	}
	kernels, err := r.kernelReports(ctx, l, kernelNames)
	if err != nil {
		return Observations{}, err
	}
	return Observations{Kernels: kernels, Networks: r.networkReports(l, networkNames)}, nil
}

// ErrNotSynced is the error of a read before the cache has listed the cluster; it is retried.
var ErrNotSynced = errors.New("the kubernetes cache is not synchronized yet")
