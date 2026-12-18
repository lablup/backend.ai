package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	schedulingv1beta1 "k8s.io/api/scheduling/v1beta1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	kcache "k8s.io/client-go/tools/cache"
)

const (
	podGroupResource = "podgroups"
	podGroupKind     = "PodGroup"
	// alphaPodGroupVersion is the version Kubernetes 1.36 serves the PodGroup API in.
	alphaPodGroupVersion = "v1alpha2"
)

// podGroupSpec is the PodGroup of a session: a gang of minCount Pods.
type podGroupSpec struct {
	name     string
	ns       string
	labels   map[string]string
	minCount int32
}

// podGroups is the PodGroup API in one version the cluster serves.
type podGroups interface {
	groupVersion() string
	// ensureGroup creates the PodGroup, as ensure does.
	ensureGroup(ctx context.Context, g podGroupSpec) error
	// labelGroup adds the label of the kernel to the PodGroup.
	labelGroup(ctx context.Context, ns, group, kernel string) error
	// removeGroup deletes the PodGroup. An absent one is success.
	removeGroup(ctx context.Context, ns, name string) error
	// groupOf returns the name of a PodGroup of the selector, empty when there is none.
	groupOf(ctx context.Context, ns, selector string) (string, error)
	// watch builds the informer of the PodGroups of the namespace with the management labels.
	watch(o Options) groupWatch
}

// groupWatch is the informer of the PodGroups of one run of the watch routine.
type groupWatch struct {
	start    func(stop <-chan struct{})
	shutdown func()
	informer kcache.SharedIndexInformer
	// get fails when the cache does not hold the PodGroup.
	get func(ns, name string) error
}

// podGroupCandidates lists the PodGroup APIs the runtime can use, the preferred first:
// v1beta1 (Kubernetes 1.37) and v1alpha2 (1.36), which needs the dynamic client.
func podGroupCandidates(c clients, limit limiter) []podGroups {
	out := []podGroups{betaGroups{client: c.typed, limit: limit}}
	if c.dynamic != nil {
		out = append(out, alphaGroups{client: c.dynamic, limit: limit})
	}
	return out
}

// servedPodGroups returns the first candidate the cluster serves. served is false when the
// cluster says it serves none; an error is a discovery failure to retry.
func servedPodGroups(client kubernetes.Interface, candidates []podGroups) (podGroups, bool, error) {
	for _, g := range candidates {
		list, err := client.Discovery().ServerResourcesForGroupVersion(g.groupVersion())
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		if slices.ContainsFunc(list.APIResources, func(r metav1.APIResource) bool { return r.Name == podGroupResource }) {
			return g, true, nil
		}
	}
	return nil, false, nil
}

func kernelLabelPatch(kernel string) []byte {
	return []byte(`{"metadata":{"labels":{"` + LabelKernelPrefix + kernel + `":"true"}}}`)
}

func managedOnly(opts *metav1.ListOptions) { opts.LabelSelector = managedSelector }

// betaGroups is the PodGroup API scheduling.k8s.io/v1beta1 through the typed client.
type betaGroups struct {
	client kubernetes.Interface
	limit  limiter
}

func (betaGroups) groupVersion() string { return schedulingv1beta1.SchemeGroupVersion.String() }

func (b betaGroups) ensureGroup(ctx context.Context, g podGroupSpec) error {
	group, err := stamp(&schedulingv1beta1.PodGroup{
		ObjectMeta: metav1.ObjectMeta{Name: g.name, Namespace: g.ns, Labels: g.labels},
		Spec: schedulingv1beta1.PodGroupSpec{SchedulingPolicy: schedulingv1beta1.PodGroupSchedulingPolicy{
			Gang: &schedulingv1beta1.GangSchedulingPolicy{MinCount: g.minCount},
		}},
	})
	if err != nil {
		return err
	}
	return ensure(ctx, b.limit, b.client.SchedulingV1beta1().PodGroups(g.ns), group)
}

func (b betaGroups) labelGroup(ctx context.Context, ns, group, kernel string) error {
	release, err := b.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	_, err = b.client.SchedulingV1beta1().PodGroups(ns).Patch(ctx, group, types.MergePatchType, kernelLabelPatch(kernel), metav1.PatchOptions{})
	if err != nil {
		return classifyCreate(err)
	}
	return nil
}

func (b betaGroups) removeGroup(ctx context.Context, ns, name string) error {
	return remove(ctx, b.limit, drop(b.client.SchedulingV1beta1().PodGroups(ns), name))
}

func (b betaGroups) groupOf(ctx context.Context, ns, selector string) (string, error) {
	groups, err := list[*schedulingv1beta1.PodGroupList](ctx, b.limit, b.client.SchedulingV1beta1().PodGroups(ns), selector)
	if err != nil || len(groups.Items) == 0 {
		return "", err
	}
	return groups.Items[0].Name, nil
}

func (b betaGroups) watch(o Options) groupWatch {
	f := informers.NewSharedInformerFactoryWithOptions(b.client, o.ResyncPeriod, informers.WithNamespace(o.Namespace), informers.WithTweakListOptions(managedOnly))
	inf := f.Scheduling().V1beta1().PodGroups()
	l := inf.Lister()
	return groupWatch{start: f.Start, shutdown: f.Shutdown, informer: inf.Informer(), get: func(ns, name string) error {
		_, err := l.PodGroups(ns).Get(name)
		return err
	}}
}

// alphaGroups is the PodGroup API scheduling.k8s.io/v1alpha2 through the dynamic client: the
// k8s.io/api of the module has no type of the version.
type alphaGroups struct {
	client dynamic.Interface
	limit  limiter
}

// alphaPodGroup is the part of a v1alpha2 PodGroup the runtime writes.
type alphaPodGroup struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata"`
	Spec              alphaPodGroupSpec `json:"spec"`
}

type alphaPodGroupSpec struct {
	SchedulingPolicy alphaSchedulingPolicy `json:"schedulingPolicy"`
}

type alphaSchedulingPolicy struct {
	Gang alphaGang `json:"gang"`
}

type alphaGang struct {
	MinCount int32 `json:"minCount"`
}

func alphaResource() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: schedulingv1beta1.GroupName, Version: alphaPodGroupVersion, Resource: podGroupResource}
}

func (alphaGroups) groupVersion() string { return alphaResource().GroupVersion().String() }

func (a alphaGroups) groups(ns string) unstructuredClient {
	return unstructuredClient{c: a.client.Resource(alphaResource()).Namespace(ns)}
}

func (a alphaGroups) ensureGroup(ctx context.Context, g podGroupSpec) error {
	body, err := json.Marshal(alphaPodGroup{
		TypeMeta:   metav1.TypeMeta{APIVersion: a.groupVersion(), Kind: podGroupKind},
		ObjectMeta: metav1.ObjectMeta{Name: g.name, Namespace: g.ns, Labels: g.labels},
		Spec:       alphaPodGroupSpec{SchedulingPolicy: alphaSchedulingPolicy{Gang: alphaGang{MinCount: g.minCount}}},
	})
	if err != nil {
		return fmt.Errorf("encode the pod group: %w", err)
	}
	group := &unstructured.Unstructured{}
	if err := group.UnmarshalJSON(body); err != nil {
		return fmt.Errorf("decode the pod group: %w", err)
	}
	group, err = stamp(group)
	if err != nil {
		return err
	}
	return ensure(ctx, a.limit, a.groups(g.ns), group)
}

func (a alphaGroups) labelGroup(ctx context.Context, ns, group, kernel string) error {
	release, err := a.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	_, err = a.client.Resource(alphaResource()).Namespace(ns).Patch(ctx, group, types.MergePatchType, kernelLabelPatch(kernel), metav1.PatchOptions{})
	if err != nil {
		return classifyCreate(err)
	}
	return nil
}

func (a alphaGroups) removeGroup(ctx context.Context, ns, name string) error {
	return remove(ctx, a.limit, drop(a.groups(ns), name))
}

func (a alphaGroups) groupOf(ctx context.Context, ns, selector string) (string, error) {
	groups, err := list[*unstructured.UnstructuredList](ctx, a.limit, a.groups(ns), selector)
	if err != nil || len(groups.Items) == 0 {
		return "", err
	}
	return groups.Items[0].GetName(), nil
}

func (a alphaGroups) watch(o Options) groupWatch {
	f := dynamicinformer.NewFilteredDynamicSharedInformerFactory(a.client, o.ResyncPeriod, o.Namespace, managedOnly)
	inf := f.ForResource(alphaResource())
	l := inf.Lister()
	return groupWatch{start: f.Start, shutdown: f.Shutdown, informer: inf.Informer(), get: func(ns, name string) error {
		_, err := l.ByNamespace(ns).Get(name)
		return err
	}}
}

// unstructuredClient is the dynamic client of one resource in the shape of a typed client, for
// ensure, list and remove.
type unstructuredClient struct{ c dynamic.ResourceInterface }

func (u unstructuredClient) Create(ctx context.Context, obj *unstructured.Unstructured, opts metav1.CreateOptions) (*unstructured.Unstructured, error) {
	return u.c.Create(ctx, obj, opts)
}

func (u unstructuredClient) Get(ctx context.Context, name string, opts metav1.GetOptions) (*unstructured.Unstructured, error) {
	return u.c.Get(ctx, name, opts)
}

func (u unstructuredClient) List(ctx context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	return u.c.List(ctx, opts)
}

func (u unstructuredClient) Delete(ctx context.Context, name string, opts metav1.DeleteOptions) error {
	return u.c.Delete(ctx, name, opts)
}
