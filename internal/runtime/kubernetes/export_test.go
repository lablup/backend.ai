package kubernetes

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
)

// KubeArch exports kubeArch for the tests of the package.
func KubeArch(a string) string { return kubeArch(a) }

// MetadataOf is the metadata client of a typed client: it lists and watches the Secrets of the
// client as metadata, as the fake clientset has no metadata API.
func MetadataOf(c kubernetes.Interface) metadata.Interface { return metaClient{c: c} }

type metaClient struct{ c kubernetes.Interface }

// IsWatchListSemanticsUnSupported tells the reflector that a watch does not stream the initial
// list, as the fake clientset does.
func (metaClient) IsWatchListSemanticsUnSupported() bool { return true }

func (m metaClient) Resource(schema.GroupVersionResource) metadata.Getter {
	return metaResource{c: m.c}
}

// metaResource and metaNamespace implement the calls the informer makes: Namespace, List and Watch.
type metaResource struct {
	metadata.ResourceInterface
	c kubernetes.Interface
}

func (m metaResource) Namespace(ns string) metadata.ResourceInterface {
	return metaNamespace{c: m.c.CoreV1().Secrets(ns)}
}

type metaNamespace struct {
	metadata.ResourceInterface
	c typedcorev1.SecretInterface
}

func (m metaNamespace) List(ctx context.Context, opts metav1.ListOptions) (*metav1.PartialObjectMetadataList, error) {
	list, err := m.c.List(ctx, opts)
	if err != nil {
		return nil, err
	}
	out := &metav1.PartialObjectMetadataList{ListMeta: list.ListMeta}
	for i := range list.Items {
		out.Items = append(out.Items, *partialOf(&list.Items[i]))
	}
	return out, nil
}

func (m metaNamespace) Watch(ctx context.Context, opts metav1.ListOptions) (watch.Interface, error) {
	w, err := m.c.Watch(ctx, opts)
	if err != nil {
		return nil, err
	}
	return watch.Filter(w, func(e watch.Event) (watch.Event, bool) {
		if s, ok := e.Object.(*corev1.Secret); ok {
			e.Object = partialOf(s)
		}
		return e, true
	}), nil
}

func partialOf(s *corev1.Secret) *metav1.PartialObjectMetadata {
	return &metav1.PartialObjectMetadata{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: s.ObjectMeta,
	}
}

// DefaultAttributeNames are the names of the model, generation and UUID attributes New takes for o.
func DefaultAttributeNames(o Options) ([]string, error) {
	o, err := o.withDefaults()
	return []string{o.GPUModelAttribute, o.GPUGenerationAttribute, o.GPUUUIDAttribute}, err
}

// SetExec gives a runtime of a fake clientset the connection of exec.
func SetExec(rt *Runtime, cfg *rest.Config) error {
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	rt.exec = &podExec{config: cfg, client: c.CoreV1().RESTClient()}
	return nil
}

// CachedNetwork is the Service and the NetworkPolicy of a network as the cache holds them, nil
// for an absent one.
func CachedNetwork(rt *Runtime, network string) (*corev1.Service, *networkingv1.NetworkPolicy) {
	l, err := rt.cache.view()
	if err != nil {
		return nil, nil
	}
	svc, err := l.svcs.Services(rt.opts.Namespace).Get(serviceName(network))
	if err != nil {
		svc = nil
	}
	policy, err := l.policies.NetworkPolicies(rt.opts.Namespace).Get(policyName(network))
	if err != nil {
		policy = nil
	}
	return svc, policy
}

// CachedWorkloads are the Deployments and the Pods as the cache holds them.
func CachedWorkloads(rt *Runtime) ([]*appsv1.Deployment, []*corev1.Pod) {
	l, err := rt.cache.view()
	if err != nil {
		return nil, nil
	}
	deployments, err := l.deployments.Deployments(rt.opts.Namespace).List(labels.Everything())
	if err != nil {
		return nil, nil
	}
	pods, err := l.pods.Pods(rt.opts.Namespace).List(labels.Everything())
	if err != nil {
		return nil, nil
	}
	return deployments, pods
}
