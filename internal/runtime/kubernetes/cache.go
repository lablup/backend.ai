package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	batchlisters "k8s.io/client-go/listers/batch/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	resourcelisters "k8s.io/client-go/listers/resource/v1"
	kcache "k8s.io/client-go/tools/cache"

	"github.com/lablup/backend.ai/internal/runtime/kubernetes/informer"
)

// listers read the objects the informers of one run hold.
type listers struct {
	pods    corelisters.PodLister
	jobs    batchlisters.JobLister
	secrets corelisters.SecretLister
	svcs    corelisters.ServiceLister
	claims  resourcelisters.ResourceClaimLister
	// groups fails when the cache does not hold the PodGroup; nil without the PodGroup API.
	groups func(ns, name string) error
	pvcs   corelisters.PersistentVolumeClaimLister
	nodes  corelisters.NodeLister
	slices resourcelisters.ResourceSliceLister
}

// cache holds the objects the informers list and watch. Every run of the watch routine builds
// its own informers and listers, so the routine can run again after it stopped.
type cache struct {
	client     kubernetes.Interface
	opts       Options
	ns         string
	candidates []podGroups
	// api is the PodGroup API the cluster was found to serve, kept for the life of the runtime.
	api atomic.Pointer[podGroups]

	cur   atomic.Pointer[listers]
	mu    sync.Mutex
	ready chan struct{}
}

func newCache(c clients, limit limiter, o Options) *cache {
	return &cache{
		client: c.typed, opts: o, ns: o.Namespace, ready: make(chan struct{}),
		candidates: podGroupCandidates(c, limit),
	}
}

// podGroups returns the PodGroup API the cluster serves. It is nil with no error when
// DisablePodGroups is set or the cluster serves none; an error is a discovery failure to retry.
func (c *cache) podGroups() (podGroups, error) {
	if c.opts.DisablePodGroups {
		return nil, nil
	}
	if g := c.api.Load(); g != nil {
		return *g, nil
	}
	g, served, err := servedPodGroups(c.client, c.candidates)
	if err != nil || !served {
		return nil, err
	}
	c.api.Store(&g)
	return g, nil
}

// view returns the listers of the run that has synchronized, or ErrNotSynced.
func (c *cache) view() (*listers, error) {
	l := c.cur.Load()
	if l == nil {
		return nil, ErrNotSynced
	}
	return l, nil
}

// readyChan returns the channel the current or the next run closes when it has synchronized.
func (c *cache) readyChan() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ready
}

// markReady closes the ready channel, unless an overlapping run has closed it.
func (c *cache) markReady() {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.ready:
	default:
		close(c.ready)
	}
}

// reset forgets the run whose listers are l: they go and the next run gets a new ready channel.
// A run that was replaced by a run that started later changes nothing.
func (c *cache) reset(l *listers) {
	if !c.cur.CompareAndSwap(l, nil) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.ready:
		c.ready = make(chan struct{})
	default:
	}
}

// run is one informer set: the factories, whose informers start together.
type run struct {
	l         *listers
	factories []informers.SharedInformerFactory
	// groups is the informer of the PodGroups; nil without the PodGroup API.
	groups *groupWatch
}

func (r *run) shutdown() {
	for _, f := range r.factories {
		f.Shutdown()
	}
	if r.groups != nil {
		r.groups.shutdown()
	}
}

// build registers the informers: the namespaced objects with the management labels, the PVCs of
// the namespace (the administrator creates them without the labels), the nodes of the dedicated
// pool, the ResourceSlices of the GPU driver and the PodGroups in the version of groups, which is
// nil without the PodGroup API. Each keeps only what the runtime reads.
func (c *cache) build(groups podGroups) (*run, error) {
	o := c.opts
	managed := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = managedSelector })
	pool := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = o.NodePoolLabel + "=" + o.NodePoolValue })
	driver := informers.WithTweakListOptions(func(opts *metav1.ListOptions) {
		opts.FieldSelector = fields.OneTermEqualSelector("spec.driver", o.GPUDriver).String()
	})
	ns := informers.WithNamespace(o.Namespace)
	namespaced := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, ns, managed)
	pvcs := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, ns)
	nodes := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, pool)
	slices := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, driver)
	r := &run{l: &listers{}, factories: []informers.SharedInformerFactory{namespaced, pvcs, nodes, slices}}
	infs := []kcache.SharedIndexInformer{
		namespaced.Core().V1().Pods().Informer(), namespaced.Batch().V1().Jobs().Informer(),
		namespaced.Core().V1().Secrets().Informer(), namespaced.Core().V1().Services().Informer(),
		namespaced.Resource().V1().ResourceClaims().Informer(),
		pvcs.Core().V1().PersistentVolumeClaims().Informer(),
		nodes.Core().V1().Nodes().Informer(), slices.Resource().V1().ResourceSlices().Informer(),
	}
	if groups != nil {
		w := groups.watch(o)
		infs = append(infs, w.informer)
		r.groups, r.l.groups = &w, w.get
	}
	for _, inf := range infs {
		if err := inf.SetTransform(informer.Transform); err != nil {
			return nil, fmt.Errorf("set the transform of an informer: %w", err)
		}
	}
	r.l.pods, r.l.jobs = namespaced.Core().V1().Pods().Lister(), namespaced.Batch().V1().Jobs().Lister()
	r.l.secrets, r.l.svcs = namespaced.Core().V1().Secrets().Lister(), namespaced.Core().V1().Services().Lister()
	r.l.claims = namespaced.Resource().V1().ResourceClaims().Lister()
	r.l.pvcs = pvcs.Core().V1().PersistentVolumeClaims().Lister()
	r.l.nodes, r.l.slices = nodes.Core().V1().Nodes().Lister(), slices.Resource().V1().ResourceSlices().Lister()
	return r, nil
}

// checkAPIs returns the PodGroup API the cluster serves, nil when DisablePodGroups is set. It
// fails when the cluster says it serves the API in none of the versions the runtime uses.
// Another discovery error is tried again after Options.DiscoveryRetry until ctx ends, and then
// it is not an error.
func (c *cache) checkAPIs(ctx context.Context) (podGroups, error) {
	if c.opts.DisablePodGroups {
		return nil, nil
	}
	for {
		g, err := c.podGroups()
		switch {
		case err == nil && g != nil:
			return g, nil
		case err == nil:
			versions := make([]string, len(c.candidates))
			for i, cand := range c.candidates {
				versions[i] = cand.groupVersion()
			}
			return nil, fmt.Errorf("the cluster serves the PodGroup API in none of %s (enable the API and its feature gate, or set DisablePodGroups)", strings.Join(versions, ", "))
		}
		select {
		case <-ctx.Done():
			return nil, nil
		case <-time.After(c.opts.DiscoveryRetry):
		}
	}
}

// watcher is the routine that runs the informers.
type watcher struct{ c *cache }

func (watcher) Name() string { return "kubernetes-watch" }

// Run checks the cluster, starts new informers, marks the cache synchronized once every one has
// listed, and returns when ctx ends. It can run again after it returned.
func (w watcher) Run(ctx context.Context) error {
	c := w.c
	groups, err := c.checkAPIs(ctx)
	if err != nil {
		return err
	}
	r, err := c.build(groups)
	if err != nil {
		return err
	}
	defer r.shutdown()
	defer c.reset(r.l)
	for _, f := range r.factories {
		f.Start(ctx.Done())
	}
	if r.groups != nil {
		r.groups.start(ctx.Done())
	}
	for _, f := range r.factories {
		for typ, ok := range f.WaitForCacheSync(ctx.Done()) {
			if ok {
				continue
			}
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("the informer of %v did not sync", typ)
		}
	}
	if r.groups != nil && !kcache.WaitForCacheSync(ctx.Done(), r.groups.informer.HasSynced) {
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("the informer of the PodGroups did not sync")
	}
	c.cur.Store(r.l)
	c.markReady()
	<-ctx.Done()
	return nil
}

func byKernel(name string) labels.Selector {
	return labels.SelectorFromSet(labels.Set{LabelKernel: name})
}

// podsOf returns the Pods of a kernel, the newest first.
func (l *listers) podsOf(ns, name string) ([]*corev1.Pod, error) {
	pods, err := l.pods.Pods(ns).List(byKernel(name))
	if err != nil {
		return nil, fmt.Errorf("list the pods of the kernel %s: %w", name, err)
	}
	slices.SortFunc(pods, func(a, b *corev1.Pod) int { return b.CreationTimestamp.Compare(a.CreationTimestamp.Time) })
	return pods, nil
}

// jobOf returns the Job of a kernel, nil when there is none.
func (l *listers) jobOf(ns, name string) (*batchv1.Job, error) {
	job, err := l.jobs.Jobs(ns).Get(name)
	if err != nil {
		return nil, ignoreNotFound(err)
	}
	return job, nil
}

// kernelNames returns the names of every kernel with an object in the cache.
func (l *listers) kernelNames(ns string) ([]string, error) {
	seen := map[string]bool{}
	pods, err := l.pods.Pods(ns).List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the pods: %w", err)
	}
	for _, p := range pods {
		seen[p.Labels[LabelKernel]] = true
	}
	jobs, err := l.jobs.Jobs(ns).List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the jobs: %w", err)
	}
	for _, j := range jobs {
		seen[j.Labels[LabelKernel]] = true
	}
	secrets, err := l.secrets.Secrets(ns).List(labels.SelectorFromSet(labels.Set{LabelKind: KindEnviron}))
	if err != nil {
		return nil, fmt.Errorf("list the environ secrets: %w", err)
	}
	for _, s := range secrets {
		seen[s.Labels[LabelKernel]] = true
	}
	delete(seen, "")
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	slices.Sort(out)
	return out, nil
}

func (l *listers) networkNames(ns string) ([]string, error) {
	svcs, err := l.svcs.Services(ns).List(labels.SelectorFromSet(labels.Set{LabelKind: KindNetwork}))
	if err != nil {
		return nil, fmt.Errorf("list the services: %w", err)
	}
	out := make([]string, 0, len(svcs))
	for _, s := range svcs {
		out = append(out, s.Labels[LabelNetwork])
	}
	slices.Sort(out)
	return out, nil
}

func ignoreNotFound(err error) error {
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
