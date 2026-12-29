package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	egv1a1 "github.com/envoyproxy/gateway/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	gwapiv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
)

// gatewayAuthPrefix is put before the name of a Gateway in the names of its two policies.
const gatewayAuthPrefix = "bai-auth-"

// tokenPattern is the characters of a component token: none of them is rewritten by Envoy
// (`%` starts a variable of a header value) or escaped in an error of the kube API.
const tokenPattern = `^[A-Za-z0-9._~+/=-]{16,}$`

const (
	kindSecurityPolicy      = "SecurityPolicy"
	kindClientTrafficPolicy = "ClientTrafficPolicy"
)

// ErrNoDynamicClient is the error of a gateway request of a runtime with no dynamic client.
var ErrNoDynamicClient = errors.New("kubernetes runtime: no dynamic client for the Envoy Gateway objects")

// ApplyGatewayAuth writes the SecurityPolicy (ext_authz and CORS) and the ClientTrafficPolicy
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
	if !regexp.MustCompile(tokenPattern).MatchString(string(auth.Token)) {
		return rejected(CodeInvalid, "the component token is shorter than 16 characters or has a character that is not allowed")
	}
	security, err := stamp(r.securityPolicy(auth))
	if err != nil {
		return err
	}
	if err := r.writePolicy(ctx, r.securityPolicies(), security); err != nil {
		return err
	}
	traffic, err := stamp(r.clientTrafficPolicy(auth))
	if err != nil {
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

func (r *Runtime) writePolicy(ctx context.Context, objects policyObjects, policy metav1.Object) error {
	fields, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(policy)
	if err != nil {
		return fmt.Errorf("encode the policy: %w", err)
	}
	return upsert(ctx, r.limit, objects, &unstructured.Unstructured{Object: fields})
}

// DeleteGatewayAuth deletes the two policies of the Gateway, the ClientTrafficPolicy first, so
// that the token is not added once the check is gone. An absent object is success. Delete the
// HTTPRoutes of the Gateway before it: without the SecurityPolicy they take every request.
func (r *Runtime) DeleteGatewayAuth(ctx context.Context, gateway string) error {
	if r.opts.DynamicClient == nil {
		return ErrNoDynamicClient
	}
	name := gatewayAuthPrefix + gateway
	if err := remove(ctx, r.limit, drop(r.clientTrafficPolicies(), name)); err != nil {
		return err
	}
	return remove(ctx, r.limit, drop(r.securityPolicies(), name))
}

// ObserveGatewayAuth reads whether the Gateway enforces its settings: Envoy Gateway accepted both
// policies for the Gateway at their current generation, and no other policy overrides or is
// merged into them.
func (r *Runtime) ObserveGatewayAuth(ctx context.Context, gateway string) (gatewayauth.Status, error) {
	if r.opts.DynamicClient == nil {
		return gatewayauth.Status{}, ErrNoDynamicClient
	}
	security, found, err := r.readPolicy(ctx, r.securityPolicies(), gatewayAuthPrefix+gateway)
	if err != nil {
		return gatewayauth.Status{}, err
	}
	if !found {
		return gatewayauth.Status{Reason: kindSecurityPolicy + " is absent"}, nil
	}
	traffic, found, err := r.readPolicy(ctx, r.clientTrafficPolicies(), gatewayAuthPrefix+gateway)
	if err != nil {
		return gatewayauth.Status{}, err
	}
	if !found {
		return gatewayauth.Status{Reason: kindClientTrafficPolicy + " is absent"}, nil
	}
	if reason := r.notApplied(security, gateway); reason != "" {
		return gatewayauth.Status{Reason: kindSecurityPolicy + ": " + reason}, nil
	}
	if reason := r.notApplied(traffic, gateway); reason != "" {
		// The message is left out: one about an invalid header may quote the token.
		reason, _, _ = strings.Cut(reason, ": ")
		return gatewayauth.Status{Reason: kindClientTrafficPolicy + ": " + reason}, nil
	}
	return gatewayauth.Status{Applied: true}, nil
}

// policyState is the generation and the status of a policy.
type policyState struct {
	Metadata metav1.ObjectMeta    `json:"metadata"`
	Status   gwapiv1.PolicyStatus `json:"status"`
}

// readPolicy reads the metadata and the status of a policy. The spec is not decoded, so the
// token of a ClientTrafficPolicy does not leave this function. found is false when it is absent.
func (r *Runtime) readPolicy(ctx context.Context, objects policyObjects, name string) (policyState, bool, error) {
	var state policyState
	obj, found, err := find(ctx, r.limit, objects, name)
	if err != nil || !found {
		return state, false, err
	}
	if err := k8sruntime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &state); err != nil {
		return state, false, fmt.Errorf("decode the policy %s: %w", name, err)
	}
	return state, true, nil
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
	port := auth.Port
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
					BackendObjectReference: gwapiv1.BackendObjectReference{Name: gwapiv1.ObjectName(auth.Service), Port: &port},
				}}},
				Path:             &auth.Path,
				HeadersToBackend: []string{"cookie"},
			},
			// A check that gets no answer rejects the request.
			FailOpen: new(false),
		},
		CORS: gatewayCORS(auth.AllowedOrigins),
	}}
	policy.TypeMeta, policy.ObjectMeta = r.policyMeta(kindSecurityPolicy, auth.Gateway)
	return policy
}

// gatewayCORS is the CORS setting of the origins of the WebUI: the Gateway answers their
// preflights without a check. It answers the preflight of another origin too, with no
// Access-Control-Allow-Origin, and sends it to no one.
func gatewayCORS(origins []string) *egv1a1.CORS {
	if len(origins) == 0 {
		return nil
	}
	cors := &egv1a1.CORS{AllowMethods: []string{"*"}, AllowHeaders: []string{"*"}, AllowCredentials: new(true)}
	for _, origin := range origins {
		cors.AllowOrigins = append(cors.AllowOrigins, egv1a1.Origin(origin))
	}
	return cors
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

// policyObjects adapts the objects of a resource of the dynamic client to the helpers of the
// typed clients.
type policyObjects struct{ r dynamic.ResourceInterface }

func (p policyObjects) Create(ctx context.Context, obj *unstructured.Unstructured, opts metav1.CreateOptions) (*unstructured.Unstructured, error) {
	return p.r.Create(ctx, obj, opts)
}

func (p policyObjects) Get(ctx context.Context, name string, opts metav1.GetOptions) (*unstructured.Unstructured, error) {
	return p.r.Get(ctx, name, opts)
}

func (p policyObjects) Update(ctx context.Context, obj *unstructured.Unstructured, opts metav1.UpdateOptions) (*unstructured.Unstructured, error) {
	return p.r.Update(ctx, obj, opts)
}

func (p policyObjects) Delete(ctx context.Context, name string, opts metav1.DeleteOptions) error {
	return p.r.Delete(ctx, name, opts)
}

func (r *Runtime) securityPolicies() policyObjects {
	return r.policies("securitypolicies")
}

func (r *Runtime) clientTrafficPolicies() policyObjects {
	return r.policies("clienttrafficpolicies")
}

func (r *Runtime) policies(resource string) policyObjects {
	return policyObjects{r: r.opts.DynamicClient.Resource(egv1a1.GroupVersion.WithResource(resource)).Namespace(r.opts.Namespace)}
}
