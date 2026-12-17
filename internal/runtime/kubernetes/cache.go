package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	schedulingv1beta1 "k8s.io/api/scheduling/v1beta1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	batchlisters "k8s.io/client-go/listers/batch/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	resourcelisters "k8s.io/client-go/listers/resource/v1"
	schedulinglisters "k8s.io/client-go/listers/scheduling/v1beta1"
	kcache "k8s.io/client-go/tools/cache"
)

const (
	podGroupAPI      = "scheduling.k8s.io/v1beta1"
	podGroupResource = "podgroups"
)

// listers read the objects the informers of one run hold.
type listers struct {
	pods    corelisters.PodLister
	jobs    batchlisters.JobLister
	secrets corelisters.SecretLister
	svcs    corelisters.ServiceLister
	claims  resourcelisters.ResourceClaimLister
	groups  schedulinglisters.PodGroupLister
	pvcs    corelisters.PersistentVolumeClaimLister
	nodes   corelisters.NodeLister
	slices  resourcelisters.ResourceSliceLister
}

// cache holds the objects the informers list and watch. Every run of the watch routine builds
// its own informers and listers, so the routine can run again after it stopped.
type cache struct {
	client kubernetes.Interface
	opts   Options
	ns     string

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

func (c *cache) markReady() {
	c.mu.Lock()
	defer c.mu.Unlock()
	close(c.ready)
}

// reset forgets the run: the listers go and the next run gets a new ready channel.
func (c *cache) reset() {
	c.cur.Store(nil)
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
}

func (r *run) shutdown() {
	for _, f := range r.factories {
		f.Shutdown()
	}
}

// build registers the informers: the namespaced objects with the management labels, the PVCs of
// the namespace (the administrator creates them without the labels), the nodes of the dedicated
// pool and the ResourceSlices of the GPU driver. Each keeps only what the runtime reads.
func (c *cache) build() (*run, error) {
	o := c.opts
	managed := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = managedSelector })
	pool := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = o.NodePoolLabel + "=" + o.NodePoolValue })
	driver := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.FieldSelector = "spec.driver=" + o.GPUDriver })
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
	if !o.DisablePodGroups {
		infs = append(infs, namespaced.Scheduling().V1beta1().PodGroups().Informer())
		r.l.groups = namespaced.Scheduling().V1beta1().PodGroups().Lister()
	}
	for _, inf := range infs {
		if err := inf.SetTransform(transform); err != nil {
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

// transform drops what the runtime does not read before an object enters the cache: the managed
// fields of every object, the data of a Secret, the spec of everything but the node of a Pod, the
// capacity of the devices of a ResourceSlice and the images of a Node.
func transform(obj any) (any, error) {
	switch o := obj.(type) {
	case *corev1.Pod:
		return &corev1.Pod{ObjectMeta: slim(o.ObjectMeta), Spec: corev1.PodSpec{NodeName: o.Spec.NodeName}, Status: o.Status}, nil
	case *corev1.Secret:
		return &corev1.Secret{ObjectMeta: slim(o.ObjectMeta), Type: o.Type}, nil
	case *corev1.Service:
		return &corev1.Service{ObjectMeta: slim(o.ObjectMeta)}, nil
	case *corev1.PersistentVolumeClaim:
		return &corev1.PersistentVolumeClaim{ObjectMeta: slim(o.ObjectMeta), Status: corev1.PersistentVolumeClaimStatus{Phase: o.Status.Phase}}, nil
	case *corev1.Node:
		return &corev1.Node{
			ObjectMeta: slim(o.ObjectMeta), Spec: corev1.NodeSpec{Unschedulable: o.Spec.Unschedulable},
			Status: corev1.NodeStatus{Conditions: o.Status.Conditions, Allocatable: o.Status.Allocatable, NodeInfo: o.Status.NodeInfo},
		}, nil
	case *batchv1.Job:
		return &batchv1.Job{ObjectMeta: slim(o.ObjectMeta), Status: o.Status}, nil
	case *resourcev1.ResourceClaim:
		return &resourcev1.ResourceClaim{ObjectMeta: slim(o.ObjectMeta)}, nil
	case *schedulingv1beta1.PodGroup:
		return &schedulingv1beta1.PodGroup{ObjectMeta: slim(o.ObjectMeta)}, nil
	case *resourcev1.ResourceSlice:
		devices := make([]resourcev1.Device, len(o.Spec.Devices))
		for i, d := range o.Spec.Devices {
			devices[i] = resourcev1.Device{Name: d.Name}
		}
		return &resourcev1.ResourceSlice{ObjectMeta: slim(o.ObjectMeta), Spec: resourcev1.ResourceSliceSpec{Driver: o.Spec.Driver, NodeName: o.Spec.NodeName, Devices: devices}}, nil
	}
	return obj, nil
}

func slim(m metav1.ObjectMeta) metav1.ObjectMeta {
	m.ManagedFields = nil
	return m
}

// checkAPIs fails when the cluster does not serve the PodGroup API the runtime was told to use.
func (c *cache) checkAPIs() error {
	if c.opts.DisablePodGroups {
		return nil
	}
	const hint = "enable the PodGroup API and its feature gate, or set DisablePodGroups"
	list, err := c.client.Discovery().ServerResourcesForGroupVersion(podGroupAPI)
	if err != nil {
		return fmt.Errorf("the cluster does not serve %s (%s): %w", podGroupAPI, hint, err)
	}
	for _, r := range list.APIResources {
		if r.Name == podGroupResource {
			return nil
		}
	}
	return fmt.Errorf("the cluster serves %s but not %s (%s)", podGroupAPI, podGroupResource, hint)
}

// watcher is the routine that runs the informers.
type watcher struct{ c *cache }

func (watcher) Name() string { return "kubernetes-watch" }

// Run checks the cluster, starts new informers, marks the cache synchronized once every one has
// listed, and returns when ctx ends. It can run again after it returned.
func (w watcher) Run(ctx context.Context) error {
	c := w.c
	if err := c.checkAPIs(); err != nil {
		return err
	}
	r, err := c.build()
	if err != nil {
		return err
	}
	defer r.shutdown()
	defer c.reset()
	for _, f := range r.factories {
		f.Start(ctx.Done())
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
