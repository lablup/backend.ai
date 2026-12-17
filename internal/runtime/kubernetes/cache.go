package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	batchlisters "k8s.io/client-go/listers/batch/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	resourcelisters "k8s.io/client-go/listers/resource/v1"
	schedulinglisters "k8s.io/client-go/listers/scheduling/v1beta1"
)

// cache holds the objects the informers list and watch.
type cache struct {
	ns      string
	pods    corelisters.PodLister
	jobs    batchlisters.JobLister
	secrets corelisters.SecretLister
	svcs    corelisters.ServiceLister
	claims  resourcelisters.ResourceClaimLister
	groups  schedulinglisters.PodGroupLister
	pvcs    corelisters.PersistentVolumeClaimLister
	nodes   corelisters.NodeLister
	slices  resourcelisters.ResourceSliceLister

	namespaced informers.SharedInformerFactory
	pvcFactory informers.SharedInformerFactory
	cluster    informers.SharedInformerFactory
	sliceFact  informers.SharedInformerFactory
	synced     atomic.Bool
	ready      chan struct{}
	readyOnce  sync.Once
}

// newCache registers the informers: the namespaced objects with the management labels, the PVCs
// of the namespace (the administrator creates them without the labels), the nodes of the
// dedicated pool and every ResourceSlice.
func newCache(client kubernetes.Interface, o Options) *cache {
	managed := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = managedSelector })
	pool := informers.WithTweakListOptions(func(opts *metav1.ListOptions) { opts.LabelSelector = o.NodePoolLabel + "=" + o.NodePoolValue })
	ns := informers.WithNamespace(o.Namespace)
	c := &cache{
		ns:         o.Namespace,
		ready:      make(chan struct{}),
		namespaced: informers.NewSharedInformerFactoryWithOptions(client, o.ResyncPeriod, ns, managed),
		pvcFactory: informers.NewSharedInformerFactoryWithOptions(client, o.ResyncPeriod, ns),
		cluster:    informers.NewSharedInformerFactoryWithOptions(client, o.ResyncPeriod, pool),
		sliceFact:  informers.NewSharedInformerFactory(client, o.ResyncPeriod),
	}
	c.pods = c.namespaced.Core().V1().Pods().Lister()
	c.jobs = c.namespaced.Batch().V1().Jobs().Lister()
	c.secrets = c.namespaced.Core().V1().Secrets().Lister()
	c.svcs = c.namespaced.Core().V1().Services().Lister()
	c.claims = c.namespaced.Resource().V1().ResourceClaims().Lister()
	if !o.DisablePodGroups {
		c.groups = c.namespaced.Scheduling().V1beta1().PodGroups().Lister()
	}
	c.pvcs = c.pvcFactory.Core().V1().PersistentVolumeClaims().Lister()
	c.nodes = c.cluster.Core().V1().Nodes().Lister()
	c.slices = c.sliceFact.Resource().V1().ResourceSlices().Lister()
	return c
}

// watcher is the routine that runs the informers.
type watcher struct{ c *cache }

func (watcher) Name() string { return "kubernetes-watch" }

// Run starts the informers, marks the cache synchronized once every one has listed, and returns
// when ctx ends.
func (w watcher) Run(ctx context.Context) error {
	factories := w.c.factories()
	for _, f := range factories {
		f.Start(ctx.Done())
	}
	for _, f := range factories {
		for typ, ok := range f.WaitForCacheSync(ctx.Done()) {
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				return fmt.Errorf("the informer of %v did not sync", typ)
			}
		}
	}
	w.c.synced.Store(true)
	w.c.readyOnce.Do(func() { close(w.c.ready) })
	<-ctx.Done()
	w.c.synced.Store(false)
	for _, f := range factories {
		f.Shutdown()
	}
	return nil
}

func (c *cache) factories() []informers.SharedInformerFactory {
	return []informers.SharedInformerFactory{c.namespaced, c.pvcFactory, c.cluster, c.sliceFact}
}

func byKernel(name string) labels.Selector {
	return labels.SelectorFromSet(labels.Set{LabelKernel: name})
}

// podsOf returns the Pods of a kernel, the newest first.
func (c *cache) podsOf(name string) ([]*corev1.Pod, error) {
	pods, err := c.pods.Pods(c.ns).List(byKernel(name))
	if err != nil {
		return nil, fmt.Errorf("list the pods of the kernel %s: %w", name, err)
	}
	slices.SortFunc(pods, func(a, b *corev1.Pod) int { return b.CreationTimestamp.Compare(a.CreationTimestamp.Time) })
	return pods, nil
}

func (c *cache) jobOf(name string) (*batchv1.Job, error) {
	job, err := c.jobs.Jobs(c.ns).Get(name)
	if err != nil {
		return nil, ignoreNotFound(err)
	}
	return job, nil
}

// kernelNames returns the names of every kernel with an object in the cache.
func (c *cache) kernelNames() []string {
	seen := map[string]bool{}
	sel := labels.Everything()
	if pods, err := c.pods.Pods(c.ns).List(sel); err == nil {
		for _, p := range pods {
			seen[p.Labels[LabelKernel]] = true
		}
	}
	if jobs, err := c.jobs.Jobs(c.ns).List(sel); err == nil {
		for _, j := range jobs {
			seen[j.Labels[LabelKernel]] = true
		}
	}
	if secrets, err := c.secrets.Secrets(c.ns).List(labels.SelectorFromSet(labels.Set{LabelKind: KindEnviron})); err == nil {
		for _, s := range secrets {
			seen[s.Labels[LabelKernel]] = true
		}
	}
	delete(seen, "")
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func (c *cache) networkNames() []string {
	svcs, err := c.svcs.Services(c.ns).List(labels.SelectorFromSet(labels.Set{LabelKind: KindNetwork}))
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(svcs))
	for _, s := range svcs {
		out = append(out, s.Labels[LabelNetwork])
	}
	slices.Sort(out)
	return out
}

func ignoreNotFound(err error) error {
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
