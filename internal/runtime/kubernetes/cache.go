package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	appslisters "k8s.io/client-go/listers/apps/v1"
	batchlisters "k8s.io/client-go/listers/batch/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	networkinglisters "k8s.io/client-go/listers/networking/v1"
	resourcelisters "k8s.io/client-go/listers/resource/v1"
	schedulinglisters "k8s.io/client-go/listers/scheduling/v1beta1"
	"k8s.io/client-go/metadata/metadatainformer"
	"k8s.io/client-go/metadata/metadatalister"
	kcache "k8s.io/client-go/tools/cache"

	"github.com/lablup/backend.ai/internal/runtime/kubernetes/informer"
)

const (
	podGroupAPI      = "scheduling.k8s.io/v1beta1"
	podGroupResource = "podgroups"
)

// secretsResource is the resource the Secret informer watches as metadata only.
func secretsResource() schema.GroupVersionResource {
	return corev1.SchemeGroupVersion.WithResource("secrets")
}

// listers read the objects the informers of one run hold.
type listers struct {
	pods     corelisters.PodLister
	jobs     batchlisters.JobLister
	secrets  metadatalister.Lister
	svcs     corelisters.ServiceLister
	claims   resourcelisters.ResourceClaimLister
	groups   schedulinglisters.PodGroupLister
	pvcs     corelisters.PersistentVolumeClaimLister
	nodes    corelisters.NodeLister
	policies networkinglisters.NetworkPolicyLister
	slices   resourcelisters.ResourceSliceLister

	deployments appslisters.DeploymentLister
	replicaSets appslisters.ReplicaSetLister
}

// cache holds the objects the informers list and watch. Every run of the watch routine builds
// its own informers and listers, so the routine can run again after it stopped.
type cache struct {
	client kubernetes.Interface
	opts   Options
	ns     string

	// afterSync runs in the watch routine once the cache has synchronized, until ctx ends.
	afterSync func(ctx context.Context, l *listers) error
	// listener is told what changes, nil when nothing listens.
	listener atomic.Pointer[listener]

	cur   atomic.Pointer[listers]
	mu    sync.Mutex
	ready chan struct{}
}

func newCache(client kubernetes.Interface, o Options) *cache {
	return &cache{client: client, opts: o, ns: o.Namespace, ready: make(chan struct{})}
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

// factory is a set of informers that start together: a typed factory or the metadata one.
type factory struct {
	start    func(stop <-chan struct{})
	unsynced func(stop <-chan struct{}) []string
	shutdown func()
}

func typed(f informers.SharedInformerFactory) factory {
	return factory{
		start: f.Start,
		unsynced: func(stop <-chan struct{}) []string {
			var out []string
			for typ, ok := range f.WaitForCacheSync(stop) {
				if !ok {
					out = append(out, typ.String())
				}
			}
			return out
		},
		shutdown: f.Shutdown,
	}
}

func partial(f metadatainformer.SharedInformerFactory) factory {
	return factory{
		start: f.Start,
		unsynced: func(stop <-chan struct{}) []string {
			var out []string
			for gvr, ok := range f.WaitForCacheSync(stop) {
				if !ok {
					out = append(out, gvr.String())
				}
			}
			return out
		},
		shutdown: f.Shutdown,
	}
}

// run is one informer set: the factories, whose informers start together.
type run struct {
	l         *listers
	factories []factory
}

func (r *run) shutdown() {
	for _, f := range r.factories {
		f.shutdown()
	}
}

// build registers the informers: the namespaced objects with the management labels, the PVCs of
// the namespace (the administrator creates them without the labels), the nodes with the node
// label key and the ResourceSlices of the GPU driver. Each keeps only what the runtime reads, and the
// Secrets are listed and watched as metadata, so their data never reaches the runtime.
func (c *cache) build() (*run, error) {
	o := c.opts
	managed := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = managedSelector })
	labeled := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = o.NodeLabelKey })
	driver := informers.WithTweakListOptions(func(opts *metav1.ListOptions) {
		opts.FieldSelector = fields.OneTermEqualSelector("spec.driver", o.GPUDriver).String()
	})
	ns := informers.WithNamespace(o.Namespace)
	namespaced := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, ns, managed)
	pvcs := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, ns)
	nodes := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, labeled)
	slices := informers.NewSharedInformerFactoryWithOptions(c.client, o.ResyncPeriod, driver)
	secrets := metadatainformer.NewFilteredSharedInformerFactory(c.opts.MetadataClient, o.ResyncPeriod, o.Namespace,
		func(opts *metav1.ListOptions) { opts.LabelSelector = managedSelector })
	secretInformer := secrets.ForResource(secretsResource()).Informer()
	r := &run{l: &listers{}, factories: []factory{typed(namespaced), typed(pvcs), typed(nodes), typed(slices), partial(secrets)}}
	infs := []kcache.SharedIndexInformer{
		secretInformer,
		namespaced.Core().V1().Pods().Informer(), namespaced.Batch().V1().Jobs().Informer(),
		namespaced.Core().V1().Services().Informer(),
		namespaced.Resource().V1().ResourceClaims().Informer(),
		pvcs.Core().V1().PersistentVolumeClaims().Informer(),
		nodes.Core().V1().Nodes().Informer(), slices.Resource().V1().ResourceSlices().Informer(),
		namespaced.Apps().V1().Deployments().Informer(), namespaced.Apps().V1().ReplicaSets().Informer(),
	}
	if !o.DisableNetworkIsolation {
		// Only an isolating runtime reads NetworkPolicies, so a cluster without the list and watch
		// permission of networkpolicies still synchronizes when the isolation is off.
		infs = append(infs, namespaced.Networking().V1().NetworkPolicies().Informer())
		r.l.policies = namespaced.Networking().V1().NetworkPolicies().Lister()
	}
	if !o.DisablePodGroups {
		infs = append(infs, namespaced.Scheduling().V1beta1().PodGroups().Informer())
		r.l.groups = namespaced.Scheduling().V1beta1().PodGroups().Lister()
	}
	for _, inf := range infs {
		if err := inf.SetTransform(informer.Transform); err != nil {
			return nil, fmt.Errorf("set the transform of an informer: %w", err)
		}
	}
	if l := c.listener.Load(); l != nil {
		if err := l.watch(changeSources{
			pods: namespaced.Core().V1().Pods().Informer(), jobs: namespaced.Batch().V1().Jobs().Informer(),
			secrets: secretInformer, services: namespaced.Core().V1().Services().Informer(),
		}); err != nil {
			return nil, err
		}
	}
	r.l.pods, r.l.jobs = namespaced.Core().V1().Pods().Lister(), namespaced.Batch().V1().Jobs().Lister()
	r.l.secrets = metadatalister.New(secretInformer.GetIndexer(), secretsResource())
	r.l.svcs = namespaced.Core().V1().Services().Lister()
	r.l.deployments, r.l.replicaSets = namespaced.Apps().V1().Deployments().Lister(), namespaced.Apps().V1().ReplicaSets().Lister()
	r.l.claims = namespaced.Resource().V1().ResourceClaims().Lister()
	r.l.pvcs = pvcs.Core().V1().PersistentVolumeClaims().Lister()
	r.l.nodes, r.l.slices = nodes.Core().V1().Nodes().Lister(), slices.Resource().V1().ResourceSlices().Lister()
	return r, nil
}

// checkAPIs fails when the cluster does not serve the PodGroup API the runtime was told to use.
// Only a group version the cluster says it does not have fails; another discovery error is
// tried again after Options.DiscoveryRetry until ctx ends, and then it is not an error.
func (c *cache) checkAPIs(ctx context.Context) error {
	if c.opts.DisablePodGroups {
		return nil
	}
	const hint = "enable the PodGroup API and its feature gate, or set DisablePodGroups"
	for {
		list, err := c.client.Discovery().ServerResourcesForGroupVersion(podGroupAPI)
		switch {
		case err == nil:
			for _, r := range list.APIResources {
				if r.Name == podGroupResource {
					return nil
				}
			}
			return fmt.Errorf("the cluster serves %s but not %s (%s)", podGroupAPI, podGroupResource, hint)
		case apierrors.IsNotFound(err):
			return fmt.Errorf("the cluster does not serve %s (%s): %w", podGroupAPI, hint, err)
		}
		select {
		case <-ctx.Done():
			return nil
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
	if err := c.checkAPIs(ctx); err != nil {
		return err
	}
	r, err := c.build()
	if err != nil {
		return err
	}
	defer r.shutdown()
	defer c.reset(r.l)
	for _, f := range r.factories {
		f.start(ctx.Done())
	}
	for _, f := range r.factories {
		if bad := f.unsynced(ctx.Done()); len(bad) > 0 {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("the informer of %v did not sync", bad)
		}
	}
	c.cur.Store(r.l)
	c.markReady()
	if l := c.listener.Load(); l != nil {
		l.resynced()
	}
	if c.afterSync == nil {
		<-ctx.Done()
		return nil
	}
	return c.afterSync(ctx, r.l)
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
	secrets, err := l.secrets.Namespace(ns).List(labels.SelectorFromSet(labels.Set{LabelKind: KindEnviron}))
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

// kernelsOfSessions counts the kernels of each session that has a Pod or a Job in the cache.
func (l *listers) kernelsOfSessions(ns string) (map[string]int, error) {
	pods, err := l.pods.Pods(ns).List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the pods: %w", err)
	}
	jobs, err := l.jobs.Jobs(ns).List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the jobs: %w", err)
	}
	counter := newKernelCounter()
	for _, p := range pods {
		counter.add(p.Labels)
	}
	for _, j := range jobs {
		counter.add(j.Labels)
	}
	return counter.counts(), nil
}

// kernelCounter counts the distinct kernels of each session from the labels of objects.
type kernelCounter map[string]map[string]bool

func newKernelCounter() kernelCounter { return kernelCounter{} }

func (c kernelCounter) add(l map[string]string) {
	s, k := l[LabelSession], l[LabelKernel]
	if s == "" || k == "" {
		return
	}
	if c[s] == nil {
		c[s] = map[string]bool{}
	}
	c[s][k] = true
}

func (c kernelCounter) counts() map[string]int {
	out := make(map[string]int, len(c))
	for s, k := range c {
		out[s] = len(k)
	}
	return out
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
