package kubernetes

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	egv1a1 "github.com/envoyproxy/gateway/api/v1alpha1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	gwapiv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
)

// gatewayAuthPrefix is put before the name of a Gateway in the names of its two policies.
const gatewayAuthPrefix = "bai-auth-"

const (
	kindSecurityPolicy      = "SecurityPolicy"
	kindClientTrafficPolicy = "ClientTrafficPolicy"
)

// ErrNoDynamicClient is the error of a gateway request of a runtime with no dynamic client.
var ErrNoDynamicClient = errors.New("kubernetes runtime: no dynamic client for the gateway objects")

// ApplyGatewayAuth writes the SecurityPolicy (ext_authz) and the ClientTrafficPolicy
// (the component token) of the Gateway, or replaces them when the settings changed. The
// SecurityPolicy is written first, so that a new token setting has a check to go to; the order
// of the writes does not order what Envoy applies.
func (r *Runtime) ApplyGatewayAuth(ctx context.Context, auth gatewayauth.Auth) (gatewayauth.Reply, error) {
	err := r.applyGatewayAuth(ctx, auth)
	if err == nil {
		return gatewayauth.Reply{}, nil
	}
	if rej, ok := err.(*rejectedError); ok {
		return gatewayauth.Reply{Rejected: true, Code: rej.code, Message: rej.message}, nil
	}
	return gatewayauth.Reply{}, err
}

func (r *Runtime) applyGatewayAuth(ctx context.Context, auth gatewayauth.Auth) error {
	if r.opts.DynamicClient == nil {
		return ErrNoDynamicClient
	}
	if !regexp.MustCompile(gatewayauth.TokenPattern).MatchString(string(auth.Token)) {
		return rejected(CodeInvalid, "the component token is shorter than 16 characters or has a character that is not allowed")
	}
	security, traffic := r.securityPolicy(auth), r.clientTrafficPolicy(auth)
	// Both are read before either is written: nothing is written when one is of another maker.
	if _, err := r.madePolicy(ctx, r.securityPolicies(), security); err != nil {
		return err
	}
	if _, err := r.madePolicy(ctx, r.clientTrafficPolicies(), traffic); err != nil {
		return err
	}
	if err := r.writePolicy(ctx, r.securityPolicies(), security); err != nil {
		return err
	}
	return withoutToken(r.writePolicy(ctx, r.clientTrafficPolicies(), traffic), string(auth.Token))
}

// withoutToken removes the token from an error: the kube API quotes the value of an invalid
// field.
func withoutToken(err error, token string) error {
	if err == nil || !strings.Contains(err.Error(), token) {
		return err
	}
	if rej, ok := err.(*rejectedError); ok {
		return rejected(rej.code, strings.ReplaceAll(rej.message, token, "[redacted]"))
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "[redacted]"))
}

// writePolicy creates the policy, or replaces the spec of the one that exists when it differs from
// the wanted one. A policy that Backend.AI did not make is a rejection.
func (r *Runtime) writePolicy(ctx context.Context, objects dynamicObjects, want metav1.Object) error {
	fields, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(want)
	if err != nil {
		return fmt.Errorf("encode the policy: %w", err)
	}
	obj := &unstructured.Unstructured{Object: fields}
	cur, found, err := find(ctx, r.limit, objects, want.GetName())
	if err != nil {
		return err
	}
	if !found {
		return add(ctx, r.limit, objects, obj)
	}
	if !madeAs(cur, obj) {
		return foreignObject(want.GetName())
	}
	if sameSpecFields(cur, obj) {
		return nil
	}
	next := cur.DeepCopy()
	next.Object["spec"] = fields["spec"]
	return replace(ctx, r.limit, objects, next)
}

// sameSpecFields reports whether the object of the cluster has the spec of the wanted one, which
// holds every default the API fills, so that a spec that was not changed is the same.
func sameSpecFields(cur, want *unstructured.Unstructured) bool {
	return equality.Semantic.DeepEqual(cur.Object["spec"], want.Object["spec"])
}

// DeleteGatewayAuth deletes the policies of the Gateway that Backend.AI made, the
// ClientTrafficPolicy first, so that the token is not added once the check is gone. Removal names
// a policy of the name of another maker, which is left. Nothing is deleted while an HTTPRoute of
// the kernel namespace other than those of Deletion.PublicHosts sends requests through the
// Gateway, since without the SecurityPolicy it takes every request; Removal names those routes. A
// route with a ListenerSet parent is one of them, as its Gateway is not read. A route of another
// namespace or of another kind is not seen. It fails when the routes cannot be listed. Absent
// policies are success.
func (r *Runtime) DeleteGatewayAuth(ctx context.Context, deletion gatewayauth.Deletion) (gatewayauth.Removal, error) {
	var removal gatewayauth.Removal
	if r.opts.DynamicClient == nil {
		return removal, ErrNoDynamicClient
	}
	named := gatewayauth.Auth{Gateway: deletion.Gateway}
	traffic, foreign, err := r.ownPolicy(ctx, r.clientTrafficPolicies(), r.clientTrafficPolicy(named))
	if err != nil {
		return removal, err
	}
	if foreign {
		removal.Foreign = append(removal.Foreign, kindClientTrafficPolicy)
	}
	security, foreign, err := r.ownPolicy(ctx, r.securityPolicies(), r.securityPolicy(named))
	if err != nil {
		return removal, err
	}
	if foreign {
		removal.Foreign = append(removal.Foreign, kindSecurityPolicy)
	}
	if traffic == nil && security == nil {
		return removal, nil
	}
	removal.Kept, err = r.keptRoutes(ctx, deletion)
	if err != nil || !removal.Deleted() {
		return removal, err
	}
	if err := r.dropPolicy(ctx, r.clientTrafficPolicies(), traffic); err != nil {
		return removal, err
	}
	return removal, r.dropPolicy(ctx, r.securityPolicies(), security)
}

// ownPolicy reads the policy of the name of want that Backend.AI made, nil when it is absent.
// foreign is true when the one of the name is of another maker, and the policy is then nil.
func (r *Runtime) ownPolicy(ctx context.Context, objects dynamicObjects, want metav1.Object) (*unstructured.Unstructured, bool, error) {
	cur, found, err := find(ctx, r.limit, objects, want.GetName())
	if err != nil || !found {
		return nil, false, err
	}
	if !madeAs(cur, want) {
		return nil, true, nil
	}
	return cur, false, nil
}

// madePolicy is ownPolicy, with a policy of another maker as a rejection.
func (r *Runtime) madePolicy(ctx context.Context, objects dynamicObjects, want metav1.Object) (*unstructured.Unstructured, error) {
	cur, foreign, err := r.ownPolicy(ctx, objects, want)
	if err == nil && foreign {
		return nil, foreignObject(want.GetName())
	}
	return cur, err
}

// dropPolicy deletes the policy that was read, and no other of its name. A nil one is absent.
func (r *Runtime) dropPolicy(ctx context.Context, objects dynamicObjects, cur *unstructured.Unstructured) error {
	if cur == nil {
		return nil
	}
	uid := cur.GetUID()
	opts := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}
	return remove(ctx, r.limit, drop(objects, cur.GetName()).with(opts))
}

// keptRoutes lists the routes of the Gateway that stop the deletion.
func (r *Runtime) keptRoutes(ctx context.Context, deletion gatewayauth.Deletion) ([]gatewayauth.Route, error) {
	objects, err := list[*unstructured.UnstructuredList](ctx, r.limit, r.httpRoutes().r, "")
	if err != nil {
		return nil, err
	}
	var kept []gatewayauth.Route
	for i := range objects.Items {
		route, err := decodeRoute(&objects.Items[i])
		if err != nil {
			return nil, err
		}
		if !r.maySendThrough(route, deletion.Gateway) {
			continue
		}
		got := r.gatewayRoute(route)
		if got.Frontend != nil && hasHostAlone(route, deletion.PublicHosts[*got.Frontend]) {
			continue
		}
		kept = append(kept, got)
	}
	slices.SortFunc(kept, func(a, b gatewayauth.Route) int { return strings.Compare(a.Name, b.Name) })
	return kept, nil
}

// hasHostAlone reports whether the route takes requests of the host name and of no other. A route
// with no host name takes every one, and an empty host is no public address.
func hasHostAlone(route gwapiv1.HTTPRoute, host string) bool {
	names := route.Spec.Hostnames
	return host != "" && len(names) > 0 &&
		!slices.ContainsFunc(names, func(name gwapiv1.Hostname) bool { return string(name) != host })
}

// maySendThrough reports whether a parent of the route is the Gateway, or a ListenerSet, whose
// Gateway the Role does not read.
func (r *Runtime) maySendThrough(route gwapiv1.HTTPRoute, gateway string) bool {
	return slices.ContainsFunc(route.Spec.ParentRefs, func(ref gwapiv1.ParentReference) bool {
		if ref.Group != nil && string(*ref.Group) != gwapiv1.GroupName {
			return false
		}
		if ref.Kind != nil && *ref.Kind == "ListenerSet" {
			return true
		}
		return (ref.Kind == nil || *ref.Kind == "Gateway") && string(ref.Name) == gateway &&
			(ref.Namespace == nil || string(*ref.Namespace) == r.opts.Namespace)
	})
}

// gatewayRoute names the route, with its frontend when Backend.AI made it.
func (r *Runtime) gatewayRoute(route gwapiv1.HTTPRoute) gatewayauth.Route {
	got := gatewayauth.Route{Name: route.Name}
	frontend, err := entity.ParseFieldID[ingressfrontend.Kind](route.Labels[LabelFrontend])
	if err != nil {
		return got
	}
	// The route of a previous address has another name, so it counts as one that may send through
	// the Gateway and keeps the settings until the address is closed.
	if meta := r.appRouteMeta(frontend); meta.Name == route.Name && madeAs(&route, &meta) {
		got.Frontend = &frontend
	}
	return got
}

// ObserveGatewayAuth reads whether the Gateway of want enforces its settings: the policies are
// made by Backend.AI and have the spec of want, Envoy Gateway accepted both for the Gateway at
// their current generation, and no other policy overrides or is merged into them. The Token of
// want is not compared; TokenHash is of the token the ClientTrafficPolicy sets.
func (r *Runtime) ObserveGatewayAuth(ctx context.Context, want gatewayauth.Auth) (gatewayauth.Status, error) {
	var status gatewayauth.Status
	if r.opts.DynamicClient == nil {
		return status, ErrNoDynamicClient
	}
	name := gatewayAuthPrefix + want.Gateway
	security, _, err := find(ctx, r.limit, r.securityPolicies(), name)
	if err != nil {
		return status, err
	}
	traffic, _, err := find(ctx, r.limit, r.clientTrafficPolicies(), name)
	if err != nil {
		return status, err
	}
	// The token of the cluster takes the place of the one of want, so that the spec around it is
	// compared and the value does not leave this function.
	want.Token = clusterToken(traffic)
	trafficWant := r.clientTrafficPolicy(want)
	if want.Token != "" && madeAs(traffic, trafficWant) {
		sum := sha256.Sum256([]byte(want.Token))
		status.TokenHash = sum[:]
	}
	// A change of either policy is told before what Envoy Gateway says of either.
	reason, err := differs(security, r.securityPolicy(want))
	if err != nil {
		return gatewayauth.Status{}, err
	}
	trafficReason, err := differs(traffic, trafficWant)
	if err != nil {
		return gatewayauth.Status{}, err
	}
	if trafficReason == "" && want.Token == "" {
		trafficReason = "it sets no token"
	}
	switch {
	case reason != "":
		status.Reason = kindSecurityPolicy + ": " + reason
	case trafficReason != "":
		status.Reason = kindClientTrafficPolicy + ": " + trafficReason
	default:
		status.Written = true
		status.Reason, err = r.refused(security, traffic, want.Gateway)
	}
	if err != nil {
		return gatewayauth.Status{}, err
	}
	status.Applied = status.Reason == ""
	return status, nil
}

// refused returns why Envoy Gateway does not say both policies are in force on the Gateway, empty
// when it does.
func (r *Runtime) refused(security, traffic *unstructured.Unstructured, gateway string) (string, error) {
	state, err := decodePolicyState(security)
	if err != nil {
		return "", err
	}
	if reason := r.notApplied(state, gateway); reason != "" {
		return kindSecurityPolicy + ": " + conditionReason(reason), nil
	}
	state, err = decodePolicyState(traffic)
	if err != nil {
		return "", err
	}
	if reason := r.notApplied(state, gateway); reason != "" {
		return kindClientTrafficPolicy + ": " + conditionReason(reason), nil
	}
	return "", nil
}

// conditionReason drops the message of a condition: the reason is saved and served by the API,
// and a message may quote the token or name an internal address.
func conditionReason(reason string) string {
	reason, _, _ = strings.Cut(reason, ": ")
	return reason
}

// clusterToken is the value the policy sets in the header of the component token, empty when the
// policy is absent or sets none.
func clusterToken(policy *unstructured.Unstructured) gatewayauth.Token {
	if policy == nil {
		return ""
	}
	var got struct {
		Spec egv1a1.ClientTrafficPolicySpec `json:"spec"`
	}
	// The error of a decode is left out: it may quote the value.
	err := k8sruntime.DefaultUnstructuredConverter.FromUnstructured(policy.Object, &got)
	if err != nil || got.Spec.Headers == nil || got.Spec.Headers.EarlyRequestHeaders == nil {
		return ""
	}
	for _, header := range got.Spec.Headers.EarlyRequestHeaders.Set {
		if string(header.Name) == gatewayauth.TokenHeader {
			return gatewayauth.Token(header.Value)
		}
	}
	return ""
}

// differs returns how the policy of the cluster is not the wanted one, empty when it is. A nil
// policy is absent.
func differs(cur *unstructured.Unstructured, want metav1.Object) (string, error) {
	if cur == nil {
		return "it is absent", nil
	}
	if !madeAs(cur, want) {
		return "it is not made by Backend.AI", nil
	}
	fields, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(want)
	if err != nil {
		return "", fmt.Errorf("encode the policy: %w", err)
	}
	if !sameSpecFields(cur, &unstructured.Unstructured{Object: fields}) {
		return "its spec was changed", nil
	}
	return "", nil
}

// decodePolicyState reads the metadata and the status of the policy. Its spec is not decoded.
func decodePolicyState(policy *unstructured.Unstructured) (policyState, error) {
	var state policyState
	if err := k8sruntime.DefaultUnstructuredConverter.FromUnstructured(policy.Object, &state); err != nil {
		return state, fmt.Errorf("decode the status of the policy %s", policy.GetName())
	}
	return state, nil
}

// policyState is the generation and the status of a policy.
type policyState struct {
	Metadata metav1.ObjectMeta    `json:"metadata"`
	Status   gwapiv1.PolicyStatus `json:"status"`
}

// notApplied returns why the status of a policy does not say it is in force on the Gateway,
// empty when it is. Only what Envoy Gateway says about this Gateway counts.
func (r *Runtime) notApplied(policy policyState, gateway string) string {
	reason := "no status of Envoy Gateway for the Gateway yet"
	for _, ancestor := range policy.Status.Ancestors {
		if !r.isGateway(ancestor, gateway) {
			continue
		}
		if reason = refusal(policy.Metadata.Generation, ancestor.Conditions); reason != "" {
			return reason
		}
	}
	return reason
}

// isGateway reports whether the entry of a policy status is of Envoy Gateway and the Gateway.
func (r *Runtime) isGateway(ancestor gwapiv1.PolicyAncestorStatus, gateway string) bool {
	ref := ancestor.AncestorRef
	return ancestor.ControllerName == egv1a1.GatewayControllerName &&
		ref.Kind != nil && *ref.Kind == "Gateway" && string(ref.Name) == gateway &&
		(ref.Namespace == nil || string(*ref.Namespace) == r.opts.Namespace)
}

// refusal returns why the conditions of a policy of the generation do not say it is in force.
// A policy merged into or overriding it for a route or a listener may change what it enforces.
func refusal(generation int64, conditions []metav1.Condition) string {
	accepted := false
	for _, c := range conditions {
		if c.ObservedGeneration != generation {
			return "the status is of an earlier generation"
		}
		switch c.Type {
		case string(egv1a1.PolicyConditionOverridden), string(egv1a1.PolicyConditionMerged):
			if c.Status == metav1.ConditionTrue {
				return c.Reason + ": " + c.Message
			}
		case string(gwapiv1.PolicyConditionAccepted):
			if c.Status != metav1.ConditionTrue {
				return c.Reason + ": " + c.Message
			}
			accepted = true
		}
	}
	if !accepted {
		return "not accepted yet"
	}
	return ""
}

func (r *Runtime) policyMeta(kind, gateway string) (metav1.TypeMeta, metav1.ObjectMeta) {
	return metav1.TypeMeta{APIVersion: egv1a1.GroupVersion.String(), Kind: kind},
		metav1.ObjectMeta{Name: gatewayAuthPrefix + gateway, Namespace: r.opts.Namespace, Labels: map[string]string{
			LabelManaged: "true", LabelKind: KindGatewayAuth,
		}}
}

func gatewayTarget(gateway string) egv1a1.PolicyTargetReferences {
	return egv1a1.PolicyTargetReferences{TargetRefs: []gwapiv1.LocalPolicyTargetReferenceWithSectionName{{
		LocalPolicyTargetReference: gwapiv1.LocalPolicyTargetReference{
			Group: gwapiv1.GroupName, Kind: "Gateway", Name: gwapiv1.ObjectName(gateway),
		},
	}}}
}

func (r *Runtime) securityPolicy(auth gatewayauth.Auth) *egv1a1.SecurityPolicy {
	// The group, the kind and the weight of the backend are the defaults of the API.
	group, kind, weight, port := gwapiv1.Group(""), gwapiv1.Kind("Service"), uint32(1), auth.Port
	policy := &egv1a1.SecurityPolicy{Spec: egv1a1.SecurityPolicySpec{
		PolicyTargetReferences: gatewayTarget(auth.Gateway),
		ExtAuth: &egv1a1.ExtAuth{
			// The HTTP mode matches a header by its exact name (Host and Authorization are
			// always sent), so each Sec-Fetch header is named.
			HeadersToExtAuth: []string{
				gatewayauth.TokenHeader, "authorization", "cookie", "origin", "access-control-request-method",
				"sec-fetch-dest", "sec-fetch-mode", "sec-fetch-site", "sec-fetch-user",
			},
			HTTP: &egv1a1.HTTPExtAuthService{
				BackendCluster: egv1a1.BackendCluster{BackendRefs: []egv1a1.BackendRef{{
					BackendObjectReference: gwapiv1.BackendObjectReference{
						Group: &group, Kind: &kind, Name: gwapiv1.ObjectName(auth.Service), Port: &port,
					},
					Weight: &weight,
				}}},
				Path:             &auth.Path,
				HeadersToBackend: []string{"cookie"},
			},
			// A check that gets no answer rejects the request.
			FailOpen: new(false),
		},
	}}
	policy.TypeMeta, policy.ObjectMeta = r.policyMeta(kindSecurityPolicy, auth.Gateway)
	return policy
}

func (r *Runtime) clientTrafficPolicy(auth gatewayauth.Auth) *egv1a1.ClientTrafficPolicy {
	policy := &egv1a1.ClientTrafficPolicy{Spec: egv1a1.ClientTrafficPolicySpec{
		PolicyTargetReferences: gatewayTarget(auth.Gateway),
		Headers: &egv1a1.HeaderSettings{EarlyRequestHeaders: &egv1a1.HTTPHeaderFilter{
			Set: []gwapiv1.HTTPHeader{{Name: gatewayauth.TokenHeader, Value: string(auth.Token)}},
		}},
	}}
	policy.TypeMeta, policy.ObjectMeta = r.policyMeta(kindClientTrafficPolicy, auth.Gateway)
	return policy
}

// dynamicObjects adapts the objects of a resource of the dynamic client to the helpers of the
// typed clients.
type dynamicObjects struct{ r dynamic.ResourceInterface }

func (p dynamicObjects) Create(ctx context.Context, obj *unstructured.Unstructured, opts metav1.CreateOptions) (*unstructured.Unstructured, error) {
	return p.r.Create(ctx, obj, opts)
}

func (p dynamicObjects) Get(ctx context.Context, name string, opts metav1.GetOptions) (*unstructured.Unstructured, error) {
	return p.r.Get(ctx, name, opts)
}

func (p dynamicObjects) Update(ctx context.Context, obj *unstructured.Unstructured, opts metav1.UpdateOptions) (*unstructured.Unstructured, error) {
	return p.r.Update(ctx, obj, opts)
}

func (p dynamicObjects) Delete(ctx context.Context, name string, opts metav1.DeleteOptions) error {
	return p.r.Delete(ctx, name, opts)
}

func (r *Runtime) securityPolicies() dynamicObjects {
	return r.policies("securitypolicies")
}

func (r *Runtime) clientTrafficPolicies() dynamicObjects {
	return r.policies("clienttrafficpolicies")
}

func (r *Runtime) policies(resource string) dynamicObjects {
	return dynamicObjects{r: r.opts.DynamicClient.Resource(egv1a1.GroupVersion.WithResource(resource)).Namespace(r.opts.Namespace)}
}
