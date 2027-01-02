package kubernetes

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"

	egv1a1 "github.com/envoyproxy/gateway/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	gwapiv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// The names of the objects of an app address. Each starts with a letter, which a Service name
// needs and an id may not.
const (
	appRoutePrefix   = "app-"
	appServicePrefix = "rg-"
	// appSessionPrefix is of the Service of the apps of a session.
	appSessionPrefix = "sn-"
	appPortPrefix    = "b-"
	// appPreviousSuffix is of the HTTPRoute of the previous address of a frontend.
	appPreviousSuffix = "-previous"
)

// corsMaxAge is the seconds a browser keeps the answer of a preflight, the default of the API.
const corsMaxAge int32 = 5

func appReply(err error) (appaddress.Reply, error) {
	if err == nil {
		return appaddress.Reply{}, nil
	}
	if rej, ok := err.(*rejectedError); ok {
		return appaddress.Reply{Rejected: true, Code: rej.code, Message: rej.message}, nil
	}
	return appaddress.Reply{}, err
}

// servicePorts gives each backend the number of its Service port, 1 to 65535. A backend keeps
// the number recorded for it. The number of another one comes from the id, not from the port of
// the backend, so that a change of that port or a Service made again leaves it. One whose number
// is taken takes the next free one in the order of the ids.
func servicePorts(recorded map[string]int32, backends []appaddress.Backend) map[ingressfrontend.BackendID]int32 {
	ports := make(map[ingressfrontend.BackendID]int32, len(backends))
	used := map[int32]bool{}
	sorted := sortedByID(backends)
	for _, b := range sorted {
		if number := recorded[b.ID.String()]; number > 0 && number <= math.MaxUint16 && !used[number] {
			ports[b.ID], used[number] = number, true
		}
	}
	for _, b := range sorted {
		if _, ok := ports[b.ID]; ok {
			continue
		}
		number := portNumber(b.ID)
		for used[number] {
			number = number%math.MaxUint16 + 1
		}
		ports[b.ID], used[number] = number, true
	}
	return ports
}

// recordedPorts is the record of the Service, nil when it has none that reads.
func recordedPorts(service *corev1.Service) map[string]int32 {
	var record map[string]int32
	if err := json.Unmarshal([]byte(service.Annotations[AnnotationAppPorts]), &record); err != nil {
		return nil
	}
	return record
}

// portNumber is the number of the Service port of the backend when no other backend takes it.
func portNumber(backend ingressfrontend.BackendID) int32 {
	// The last bytes of a UUIDv7 are random.
	id := backend.UUID()
	return int32(binary.BigEndian.Uint16(id[len(id)-2:]))%math.MaxUint16 + 1
}

func sortedByID(backends []appaddress.Backend) []appaddress.Backend {
	return slices.SortedFunc(slices.Values(backends), func(a, b appaddress.Backend) int {
		return cmp.Compare(a.ID.String(), b.ID.String())
	})
}

// groupService is the Service of a replica group, which selects the ready Pods that receive
// requests: the Pods of the sessions that LabelReplica labelled so, and the replica Pods of its
// Deployment, whose template has the label. Both kinds run while a group moves to a Deployment.
func groupService(group replicagroup.ReplicaGroupID) appServiceOf {
	id := group.String()
	return appServiceOf{
		name:     appServicePrefix + id,
		labels:   map[string]string{LabelManaged: "true", LabelKind: KindAppService, LabelReplicaGroup: id},
		selector: map[string]string{LabelManaged: "true", LabelReplicaGroup: id, LabelReceiving: "true"},
	}
}

// sessionService is the Service of the apps of a session, which selects the Pod of its main
// kernel.
func sessionService(session entity.SessionID, kernel entity.KernelID) appServiceOf {
	id := session.String()
	return appServiceOf{
		name:     appSessionPrefix + id,
		labels:   map[string]string{LabelManaged: "true", LabelKind: KindAppService, LabelSession: id},
		selector: map[string]string{LabelManaged: "true", LabelKernel: kernel.String()},
	}
}

// appServiceOf is what differs between the Services of apps.
type appServiceOf struct {
	name             string
	labels, selector map[string]string
}

// appService is a Service of apps with the numbers of its ports, which it records. Its ports are
// in the order of the backend ids, so that the same backends in another order make no write.
func (r *Runtime) appService(of appServiceOf, backends []appaddress.Backend, numbers map[ingressfrontend.BackendID]int32) (*corev1.Service, error) {
	ports := make([]corev1.ServicePort, 0, len(backends))
	record := make(map[string]int32, len(backends))
	for _, b := range sortedByID(backends) {
		target := intstr.FromString(ServicePortName)
		if b.Port != nil {
			target = intstr.FromInt32(*b.Port)
		}
		record[b.ID.String()] = numbers[b.ID]
		ports = append(ports, corev1.ServicePort{
			Name: appPortPrefix + strconv.Itoa(int(numbers[b.ID])), Protocol: corev1.ProtocolTCP, Port: numbers[b.ID], TargetPort: target,
		})
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return nil, fmt.Errorf("encode the ports of the Service %s: %w", of.name, err)
	}
	// Set as the API would fill it, so that the spec of the cluster compares with it.
	internal := corev1.ServiceInternalTrafficPolicyCluster
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name: of.name, Namespace: r.opts.Namespace, Labels: of.labels,
			Annotations: map[string]string{AnnotationAppPorts: string(encoded)},
		},
		Spec: corev1.ServiceSpec{
			Type: corev1.ServiceTypeClusterIP, SessionAffinity: corev1.ServiceAffinityNone, Ports: ports,
			InternalTrafficPolicy: &internal, Selector: of.selector,
		},
	}, nil
}

func (r *Runtime) writeAppService(ctx context.Context, of appServiceOf, backends []appaddress.Backend) error {
	services := r.client.CoreV1().Services(r.opts.Namespace)
	cur, found, err := find[*corev1.Service](ctx, r.limit, services, of.name)
	if err != nil {
		return err
	}
	var recorded map[string]int32
	if found {
		if !madeAs(cur, &metav1.ObjectMeta{Labels: of.labels}) {
			return foreignObject(of.name)
		}
		recorded = recordedPorts(cur)
	}
	want, err := r.appService(of, backends, servicePorts(recorded, backends))
	if err != nil {
		return err
	}
	if !found {
		return add(ctx, r.limit, services, want)
	}
	// Only the addresses the cluster gave are kept; a change of any other field is reverted.
	next := cur.DeepCopy()
	next.Spec = want.Spec
	next.Spec.ClusterIP, next.Spec.ClusterIPs = cur.Spec.ClusterIP, cur.Spec.ClusterIPs
	next.Spec.IPFamilies, next.Spec.IPFamilyPolicy = cur.Spec.IPFamilies, cur.Spec.IPFamilyPolicy
	record := want.Annotations[AnnotationAppPorts]
	if equality.Semantic.DeepEqual(next.Spec, cur.Spec) && cur.Annotations[AnnotationAppPorts] == record {
		return nil
	}
	if next.Annotations == nil {
		next.Annotations = map[string]string{}
	}
	next.Annotations[AnnotationAppPorts] = record
	return replace(ctx, r.limit, services, next)
}

// routeOf is what differs between the HTTPRoutes of apps.
type routeOf struct {
	frontend ingressfrontend.FrontendID
	previous bool
	gateway  appaddress.Gateway
	hostname string
	origins  []string
	backends []routeBackend
}

// httpRoute is an HTTPRoute of apps. Every field the API would fill is set, so that the
// spec of the cluster compares with it. Each rule removes the header of the component token, so
// that it does not reach the app on a route the ext_authz settings do not apply to.
func (r *Runtime) httpRoute(of routeOf) *gwapiv1.HTTPRoute {
	group, kind := gwapiv1.Group(gwapiv1.GroupName), gwapiv1.Kind("Gateway")
	namespace := gwapiv1.Namespace(orDefault(of.gateway.Namespace, r.opts.Namespace))
	listener := gwapiv1.PortNumber(of.gateway.Port)
	rules := []gwapiv1.HTTPRouteRule{appRule(of.backends)}
	if len(of.origins) > 0 {
		rules = slices.Insert(rules, 0, corsRule(appRule(of.backends), of.origins))
	}
	return &gwapiv1.HTTPRoute{
		TypeMeta:   metav1.TypeMeta{APIVersion: gwapiv1.GroupVersion.String(), Kind: "HTTPRoute"},
		ObjectMeta: r.addressRouteMeta(of.frontend, of.previous),
		Spec: gwapiv1.HTTPRouteSpec{
			CommonRouteSpec: gwapiv1.CommonRouteSpec{ParentRefs: []gwapiv1.ParentReference{{
				Group: &group, Kind: &kind, Namespace: &namespace, Name: gwapiv1.ObjectName(of.gateway.Name), Port: &listener,
			}}},
			Hostnames: []gwapiv1.Hostname{gwapiv1.Hostname(of.hostname)},
			Rules:     rules,
		},
	}
}

func (r *Runtime) appRouteMeta(frontend ingressfrontend.FrontendID) metav1.ObjectMeta {
	id := frontend.String()
	return metav1.ObjectMeta{Name: appRoutePrefix + id, Namespace: r.opts.Namespace, Labels: map[string]string{
		LabelManaged: "true", LabelKind: KindAppRoute, LabelFrontend: id,
	}}
}

// addressRouteMeta is the meta of the HTTPRoute of the current or the previous address of the
// frontend. Both have the labels of the frontend.
func (r *Runtime) addressRouteMeta(frontend ingressfrontend.FrontendID, previous bool) metav1.ObjectMeta {
	meta := r.appRouteMeta(frontend)
	if previous {
		meta.Name += appPreviousSuffix
	}
	return meta
}

// routeBackend is a Service of an HTTPRoute, its port of the backend and its share of the
// requests.
type routeBackend struct {
	service string
	port    int32
	weight  int32
}

// appRule sends every request to the backends in their ratio.
func appRule(backends []routeBackend) gwapiv1.HTTPRouteRule {
	pathType, path := gwapiv1.PathMatchPathPrefix, "/"
	// Zero turns off the 15 second timeout of Envoy, which cuts a long inference or an SSE answer.
	noTimeout := gwapiv1.Duration("0s")
	refs := make([]gwapiv1.HTTPBackendRef, 0, len(backends))
	for _, b := range backends {
		group, kind, weight, number := gwapiv1.Group(""), gwapiv1.Kind("Service"), b.weight, gwapiv1.PortNumber(b.port)
		refs = append(refs, gwapiv1.HTTPBackendRef{BackendRef: gwapiv1.BackendRef{
			BackendObjectReference: gwapiv1.BackendObjectReference{
				Group: &group, Kind: &kind, Name: gwapiv1.ObjectName(b.service), Port: &number,
			},
			Weight: &weight,
		}})
	}
	return gwapiv1.HTTPRouteRule{
		Matches: []gwapiv1.HTTPRouteMatch{{Path: &gwapiv1.HTTPPathMatch{Type: &pathType, Value: &path}}},
		Filters: []gwapiv1.HTTPRouteFilter{{
			Type:                  gwapiv1.HTTPRouteFilterRequestHeaderModifier,
			RequestHeaderModifier: &gwapiv1.HTTPHeaderFilter{Remove: []string{gatewayauth.TokenHeader}},
		}},
		BackendRefs: refs,
		Timeouts:    &gwapiv1.HTTPRouteTimeouts{Request: &noTimeout},
	}
}

// corsRule limits the rule to the requests of the origins and answers their CORS with
// credentials. A request of another origin goes to the rule without it.
func corsRule(rule gwapiv1.HTTPRouteRule, origins []string) gwapiv1.HTTPRouteRule {
	path := rule.Matches[0].Path
	rule.Matches = nil
	cors := &gwapiv1.HTTPCORSFilter{
		AllowCredentials: new(true), MaxAge: corsMaxAge,
		AllowMethods: []gwapiv1.HTTPMethodWithWildcard{"*"}, AllowHeaders: []gwapiv1.HTTPHeaderName{"*"},
	}
	for _, origin := range origins {
		exact := gwapiv1.HeaderMatchExact
		rule.Matches = append(rule.Matches, gwapiv1.HTTPRouteMatch{
			Path: path, Headers: []gwapiv1.HTTPHeaderMatch{{Type: &exact, Name: "origin", Value: origin}},
		})
		cors.AllowOrigins = append(cors.AllowOrigins, gwapiv1.CORSOrigin(origin))
	}
	rule.Filters = append(rule.Filters, gwapiv1.HTTPRouteFilter{Type: gwapiv1.HTTPRouteFilterCORS, CORS: cors})
	return rule
}

func (r *Runtime) writeAppRoute(ctx context.Context, want *gwapiv1.HTTPRoute) error {
	fields, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(want)
	if err != nil {
		return fmt.Errorf("encode the HTTPRoute: %w", err)
	}
	obj := &unstructured.Unstructured{Object: fields}
	routes := r.httpRoutes()
	cur, found, err := find[*unstructured.Unstructured](ctx, r.limit, routes, want.Name)
	if err != nil {
		return err
	}
	if !found {
		return add(ctx, r.limit, routes, obj)
	}
	if !madeAs(cur, obj) {
		return foreignObject(want.Name)
	}
	route, err := decodeRoute(cur)
	if err != nil {
		return err
	}
	if equality.Semantic.DeepEqual(route.Spec, want.Spec) {
		return nil
	}
	next := cur.DeepCopy()
	next.Object["spec"] = fields["spec"]
	return replace(ctx, r.limit, routes, next)
}

func decodeRoute(obj *unstructured.Unstructured) (gwapiv1.HTTPRoute, error) {
	var route gwapiv1.HTTPRoute
	if err := k8sruntime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &route); err != nil {
		return route, fmt.Errorf("decode the HTTPRoute %s: %w", obj.GetName(), err)
	}
	return route, nil
}

func (r *Runtime) httpRoutes() dynamicObjects {
	return dynamicObjects{r: r.opts.DynamicClient.Resource(httpRouteResource()).Namespace(r.opts.Namespace)}
}

func httpRouteResource() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: gwapiv1.GroupName, Version: gwapiv1.GroupVersion.Version, Resource: "httproutes"}
}

func (r *Runtime) deleteRoute(ctx context.Context, meta metav1.ObjectMeta) error {
	if r.opts.DynamicClient == nil {
		return ErrNoDynamicClient
	}
	return removeMade[*unstructured.Unstructured](ctx, r.limit, r.httpRoutes(), &meta)
}

// observeRoute reads the status of the HTTPRoute of meta, false when there is none.
func (r *Runtime) observeRoute(ctx context.Context, meta metav1.ObjectMeta) (appaddress.Status, bool, error) {
	obj, found, err := find[*unstructured.Unstructured](ctx, r.limit, r.httpRoutes(), meta.Name)
	if err != nil || !found {
		return appaddress.Status{}, false, err
	}
	if !madeAs(obj, &meta) {
		return appaddress.Status{State: appaddress.StateRefused, Reason: foreignObject(meta.Name).Error()}, true, nil
	}
	route, err := decodeRoute(obj)
	if err != nil {
		return appaddress.Status{}, false, err
	}
	return routeStatus(route), true, nil
}

func routeStatus(route gwapiv1.HTTPRoute) appaddress.Status {
	for _, parent := range route.Status.Parents {
		if parent.ControllerName != egv1a1.GatewayControllerName || len(route.Spec.ParentRefs) == 0 {
			continue
		}
		if equality.Semantic.DeepEqual(parent.ParentRef, route.Spec.ParentRefs[0]) {
			return conditionStatus(route.Generation, parent.Conditions)
		}
	}
	return appaddress.Status{State: appaddress.StatePending, Reason: appaddress.ReasonNoRouteStatus}
}

// conditionStatus is the status the conditions of a route of the generation give. A condition of
// an earlier generation says nothing about the route of now.
func conditionStatus(generation int64, conditions []metav1.Condition) appaddress.Status {
	wanted := map[string]bool{string(gwapiv1.RouteConditionAccepted): false, string(gwapiv1.RouteConditionResolvedRefs): false}
	unresolved := ""
	for _, c := range conditions {
		if c.ObservedGeneration != generation {
			continue
		}
		if c.Type == string(gwapiv1.RouteConditionPartiallyInvalid) && c.Status == metav1.ConditionTrue {
			return appaddress.Status{State: appaddress.StateRefused, Reason: c.Reason + ": " + c.Message}
		}
		if _, ok := wanted[c.Type]; !ok {
			continue
		}
		// Envoy Gateway may read the route before it has seen its new Service.
		if c.Type == string(gwapiv1.RouteConditionResolvedRefs) && c.Status == metav1.ConditionFalse &&
			c.Reason == string(gwapiv1.RouteReasonBackendNotFound) {
			unresolved = c.Reason + ": " + c.Message
			continue
		}
		if c.Status == metav1.ConditionFalse {
			return appaddress.Status{State: appaddress.StateRefused, Reason: c.Reason + ": " + c.Message}
		}
		wanted[c.Type] = c.Status == metav1.ConditionTrue
	}
	if unresolved != "" {
		return appaddress.Status{State: appaddress.StatePending, Reason: unresolved}
	}
	for _, ok := range wanted {
		if !ok {
			return appaddress.Status{State: appaddress.StatePending, Reason: "not accepted yet"}
		}
	}
	return appaddress.Status{State: appaddress.StateApplied}
}

// madeAs reports whether the object that has the name of the wanted one has its labels, so
// Backend.AI made it for the same id.
func madeAs(cur, want metav1.Object) bool {
	labels := cur.GetLabels()
	for key, value := range want.GetLabels() {
		if labels[key] != value {
			return false
		}
	}
	return true
}

func foreignObject(name string) *rejectedError {
	return rejected(CodeSpecConflict, name+" already exists and is not made by Backend.AI")
}

// add creates an object that was not there.
func add[T metav1.Object, C writer[T]](ctx context.Context, l limiter, c C, obj T) error {
	release, err := l.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if _, err := c.Create(ctx, obj, metav1.CreateOptions{}); err != nil {
		return classifyCreate(err)
	}
	return nil
}

// remover is the part of a client that reads and deletes an object.
type remover[T metav1.Object] interface {
	getter[T]
	eraser
}

// removeMade deletes the object of the name of want when it is the one that was read and has the
// labels of want.
func removeMade[T metav1.Object, C remover[T]](ctx context.Context, l limiter, c C, want metav1.Object) error {
	cur, found, err := find[T](ctx, l, c, want.GetName())
	if err != nil || !found || !madeAs(cur, want) {
		return err
	}
	uid := cur.GetUID()
	return remove(ctx, l, drop(c, want.GetName()).with(metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}))
}
