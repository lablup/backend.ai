//go:build integration

package integration

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	kubernetesruntime "github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// The test of the authentication of a Gateway (BEP-1092) needs the cluster of
// scripts/k8s-local.sh, which installs Envoy Gateway, the variables of `k8s-local.sh env` and the
// kubeconfig (BAI_K8S_KUBECONFIG) and kubectl for the objects an administrator prepares. It needs
// no database. It builds its servers into an image (go, docker) and loads it into the cluster
// (kind). The runtime uses the ServiceAccount token, so deploy/k8s/rbac.yaml is checked too.

const (
	authGateway = "it-auth"
	webuiOrigin = "https://webui.example.com"
	// gatewayWait bounds a wait for the cluster: the images of the servers and of Envoy are pulled.
	gatewayWait = 4 * time.Minute
	// clientValue is what a client sends in place of a token.
	clientValue = "value-of-the-client"
)

type staticToken string

func (s staticToken) Token(context.Context) (string, error) { return string(s), nil }

type gatewayCluster struct {
	t          *testing.T
	kubeconfig string
	url        string
}

// kubectl runs kubectl with the administrator kubeconfig; stdin is not printed.
func (g *gatewayCluster) kubectl(ctx context.Context, stdin string, args ...string) string {
	g.t.Helper()
	cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", g.kubeconfig}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		g.t.Fatalf("kubectl %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// forward forwards a local port to the Envoy of the Gateway for the time of the test.
func (g *gatewayCluster) forward() {
	g.t.Helper()
	var service string
	waitUntil(g.t, "the Envoy of the Gateway", gatewayWait, func() bool {
		service = strings.TrimSpace(g.kubectl(g.t.Context(), "", "-n", "envoy-gateway-system", "get", "service",
			"-l", "gateway.envoyproxy.io/owning-gateway-name="+authGateway, "-o", "name"))
		return service != ""
	})
	g.kubectl(g.t.Context(), "", "-n", "envoy-gateway-system", "wait", "--for=condition=Available", "deployment",
		"-l", "gateway.envoyproxy.io/owning-gateway-name="+authGateway, "--timeout=240s")
	cmd := exec.CommandContext(g.t.Context(), "kubectl", "--kubeconfig", g.kubeconfig, "-n", "envoy-gateway-system",
		"port-forward", service, ":80")
	out, err := cmd.StdoutPipe()
	if err != nil {
		g.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		g.t.Fatal(err)
	}
	g.t.Cleanup(func() { _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		g.t.Fatalf("port-forward: %v", err)
	}
	address := regexp.MustCompile(`127\.0\.0\.1:\d+`).FindString(line)
	if address == "" {
		g.t.Fatalf("no address in %q", line)
	}
	g.url = "http://" + address
	go func() { _, _ = io.Copy(io.Discard, out) }()
}

// tool is one run of a program on the machine of the test.
type tool struct {
	env   []string
	stdin string
}

func (g *gatewayCluster) run(with tool, name string, args ...string) string {
	g.t.Helper()
	cmd := exec.CommandContext(g.t.Context(), name, args...)
	cmd.Env = append(os.Environ(), with.env...)
	cmd.Stdin = strings.NewReader(with.stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		g.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// loadServer builds the image of testdata/gatewayauthserver and loads it into the kind cluster.
func (g *gatewayCluster) loadServer() string {
	g.t.Helper()
	cluster, found := strings.CutPrefix(g.kubectl(g.t.Context(), "", "config", "current-context"), "kind-")
	if !found {
		g.t.Skip("the kubeconfig is not of a kind cluster")
	}
	cluster = strings.TrimSpace(cluster)
	arch := g.kubectl(g.t.Context(), "", "get", "nodes", "-o", "jsonpath={.items[0].status.nodeInfo.architecture}")
	dir := g.t.TempDir()
	g.run(tool{env: []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=" + arch}}, "go", "build", "-tags", "integration",
		"-o", filepath.Join(dir, "server"), "./testdata/gatewayauthserver")
	image := "bai-it/gateway-auth-server:" + cluster
	g.run(tool{stdin: "FROM scratch\nCOPY server /server\nENTRYPOINT [\"/server\"]\n"}, "docker", "build", "-q", "-t", image, "-f", "-", dir)
	g.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(g.t.Context()), cleanupWithin)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "docker", "rmi", image).CombinedOutput(); err != nil {
			g.t.Errorf("remove the image: %v\n%s", err, out)
		}
	})
	g.run(tool{}, "kind", "load", "docker-image", image, "--name", cluster)
	return image
}

func (g *gatewayCluster) manifest(image string) string {
	g.t.Helper()
	raw, err := os.ReadFile("testdata/gateway_auth.yaml")
	if err != nil {
		g.t.Fatal(err)
	}
	return strings.ReplaceAll(string(raw), "__IMAGE__", image)
}

// gatewayResponse is a response of the Gateway; app holds the headers the app received, nil when the
// request did not reach it.
type gatewayResponse struct {
	status int
	header http.Header
	app    map[string][]string
}

func (g *gatewayCluster) request(method, path string, headers map[string]string) gatewayResponse {
	g.t.Helper()
	req, err := http.NewRequestWithContext(g.t.Context(), method, g.url+path, nil)
	if err != nil {
		g.t.Fatal(err)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		g.t.Fatal(err)
	}
	out := gatewayResponse{status: resp.StatusCode, header: resp.Header}
	if resp.StatusCode == http.StatusOK && len(raw) > 0 {
		if err := json.Unmarshal(raw, &out.app); err != nil {
			g.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return out
}

func (g *gatewayCluster) waitStatus(path string, want int) {
	g.t.Helper()
	waitUntil(g.t, path+" to answer "+http.StatusText(want), gatewayWait, func() bool {
		return g.request(http.MethodGet, path, nil).status == want
	})
}

func newToken(t *testing.T) gatewayauth.Token {
	t.Helper()
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return gatewayauth.Token(base64.RawURLEncoding.EncodeToString(raw))
}

func authRuntime(t *testing.T) *kubernetesruntime.Runtime {
	t.Helper()
	address, ca, token := os.Getenv(envK8sAPIServer), os.Getenv(envK8sCA), os.Getenv(envK8sToken)
	if address == "" || ca == "" || token == "" {
		t.Skipf("%s, %s and %s are not set (scripts/k8s-local.sh env)", envK8sAPIServer, envK8sCA, envK8sToken)
	}
	caPEM, err := base64.StdEncoding.DecodeString(ca)
	if err != nil {
		t.Fatalf("%s is not base64: %v", envK8sCA, err)
	}
	rt, err := kubernetesruntime.New(t.Context(), kubernetesruntime.Options{
		Address: address, CAData: caPEM, Token: staticToken(token), Namespace: k8sNamespace,
	})
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func applyGatewayAuth(t *testing.T, rt *kubernetesruntime.Runtime, auth gatewayauth.Auth) {
	t.Helper()
	reply, err := rt.ApplyGatewayAuth(t.Context(), auth)
	if err != nil || reply.Rejected {
		t.Fatalf("apply: %+v, %v", reply, err)
	}
}

// gatewayState is whether the settings are to be applied on the Gateway.
type gatewayState struct {
	auth    gatewayauth.Auth
	applied bool
}

func waitApplied(t *testing.T, rt *kubernetesruntime.Runtime, want gatewayState) gatewayauth.Status {
	t.Helper()
	var status gatewayauth.Status
	waitUntil(t, "the settings of the Gateway to change their state", gatewayWait, func() bool {
		var err error
		if status, err = rt.ObserveGatewayAuth(t.Context(), want.auth); err != nil {
			t.Fatal(err)
		}
		return status.Applied == want.applied
	})
	return status
}

func TestKubernetesGatewayAuth(t *testing.T) {
	rt := authRuntime(t)
	kubeconfig := os.Getenv(envK8sKubeconfig)
	if kubeconfig == "" {
		t.Skipf("%s is not set", envK8sKubeconfig)
	}
	g := &gatewayCluster{t: t, kubeconfig: kubeconfig}
	token := newToken(t)
	ctx := t.Context()
	manifest := g.manifest(g.loadServer())
	g.kubectl(ctx, string(token), "-n", k8sNamespace, "create", "secret", "generic", "it-auth-token", "--from-file=token=/dev/stdin")
	g.kubectl(ctx, manifest, "-n", k8sNamespace, "apply", "-f", "-")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), cleanupWithin)
		defer cancel()
		// The routes are deleted first: the settings are kept while one remains.
		g.kubectl(ctx, manifest, "-n", k8sNamespace, "delete", "--ignore-not-found", "-f", "-")
		if removal, err := rt.DeleteGatewayAuth(ctx, gatewayauth.Deletion{Gateway: authGateway}); err != nil || !removal.Deleted() {
			t.Errorf("removal = %+v, %v", removal, err)
		}
		g.kubectl(ctx, "", "-n", k8sNamespace, "delete", "--ignore-not-found", "secret/it-auth-token")
	})
	g.kubectl(ctx, "", "-n", k8sNamespace, "wait", "--for=condition=Available",
		"deployment/it-auth-app", "deployment/it-auth-authz", "--timeout=240s")

	auth := gatewayauth.Auth{
		Gateway: authGateway, Service: "it-auth-authz", Port: 8000, Path: "/check", Token: token,
	}
	applyGatewayAuth(t, rt, auth)
	waitApplied(t, rt, gatewayState{auth: auth, applied: true})
	g.forward()
	g.waitStatus("/plain/allow", http.StatusOK)

	t.Run("a denied request does not reach the app", func(t *testing.T) {
		if got := g.request(http.MethodGet, "/plain/deny", nil); got.status != http.StatusUnauthorized || got.app != nil {
			t.Errorf("status = %d, app reached = %v", got.status, got.app != nil)
		}
	})
	t.Run("the token replaces the header of the client and does not reach the app", func(t *testing.T) {
		for _, path := range []string{"/plain/allow", "/filtered/allow"} {
			got := g.request(http.MethodGet, path, map[string]string{gatewayauth.TokenHeader: clientValue})
			if got.status != http.StatusOK || got.app == nil {
				t.Fatalf("%s: status = %d", path, got.status)
			}
			if _, leaked := got.app[gatewayauth.TokenHeader]; leaked {
				t.Errorf("%s: the app received the token header", path)
			}
		}
	})
	t.Run("the check removes Authorization and rewrites Cookie", func(t *testing.T) {
		got := g.request(http.MethodGet, "/plain/rewrite", map[string]string{"Authorization": "Bearer app", "Cookie": "a=1; b=2"})
		if got.status != http.StatusOK || got.app == nil {
			t.Fatalf("status = %d", got.status)
		}
		if _, found := got.app["authorization"]; found || !slices.Equal(got.app["cookie"], []string{"b=2"}) {
			t.Errorf("authorization found = %v, cookie = %v, want only b=2", found, got.app["cookie"])
		}
	})
	t.Run("the Gateway answers the preflight of the WebUI", func(t *testing.T) {
		got := g.request(http.MethodOptions, "/plain/deny", map[string]string{
			"Origin": webuiOrigin, "Access-Control-Request-Method": http.MethodPut, "Access-Control-Request-Headers": "authorization",
		})
		// /deny is refused by the check, so a 200 shows that it was not asked.
		if got.status != http.StatusOK || got.header.Get("Access-Control-Allow-Origin") != webuiOrigin {
			t.Errorf("status = %d, allow origin = %q", got.status, got.header.Get("Access-Control-Allow-Origin"))
		}
		if m, h := got.header.Get("Access-Control-Allow-Methods"), got.header.Get("Access-Control-Allow-Headers"); !strings.Contains(m, http.MethodPut) && m != "*" || !strings.Contains(h, "authorization") {
			t.Errorf("allow methods = %q, allow headers = %q, want the requested ones", m, h)
		}
	})
	t.Run("a route with its own policy leaves the settings not applied", func(t *testing.T) {
		g.kubectl(t.Context(), `apiVersion: gateway.envoyproxy.io/v1alpha1
kind: SecurityPolicy
metadata: {name: it-auth-route}
spec:
  targetRefs: [{group: gateway.networking.k8s.io, kind: HTTPRoute, name: it-auth-plain}]
  cors: {allowOrigins: ["https://app.example.com"]}
`, "-n", k8sNamespace, "apply", "-f", "-")
		status := waitApplied(t, rt, gatewayState{auth: auth})
		if !strings.Contains(status.Reason, "Overridden") {
			t.Errorf("reason = %q", status.Reason)
		}
		g.kubectl(t.Context(), "", "-n", k8sNamespace, "delete", "securitypolicy", "it-auth-route")
		waitApplied(t, rt, gatewayState{auth: auth, applied: true})
	})
	t.Run("a changed token replaces the one Envoy sends", func(t *testing.T) {
		next := auth
		next.Token = newToken(t)
		applyGatewayAuth(t, rt, next)
		g.waitStatus("/plain/allow", http.StatusForbidden)
		applyGatewayAuth(t, rt, auth)
		g.waitStatus("/plain/allow", http.StatusOK)
	})
	t.Run("a stopped ext_authz server rejects the requests", func(t *testing.T) {
		g.kubectl(t.Context(), "", "-n", k8sNamespace, "scale", "deployment/it-auth-authz", "--replicas=0")
		waitApplied(t, rt, gatewayState{auth: auth})
		waitUntil(t, "the requests to be rejected", gatewayWait, func() bool {
			got := g.request(http.MethodGet, "/plain/allow", nil)
			return got.status >= http.StatusForbidden && got.app == nil
		})
		g.kubectl(t.Context(), "", "-n", k8sNamespace, "scale", "deployment/it-auth-authz", "--replicas=1")
		waitApplied(t, rt, gatewayState{auth: auth, applied: true})
		g.waitStatus("/plain/allow", http.StatusOK)
	})
	t.Run("deleting the settings leaves them not applied", func(t *testing.T) {
		deletion := gatewayauth.Deletion{Gateway: authGateway}
		removal, err := rt.DeleteGatewayAuth(t.Context(), deletion)
		if err != nil || len(removal.Kept) != 2 {
			t.Fatalf("removal = %+v, %v, want the two routes kept", removal, err)
		}
		g.kubectl(t.Context(), "", "-n", k8sNamespace, "delete", "httproute", "it-auth-plain", "it-auth-filtered")
		if removal, err = rt.DeleteGatewayAuth(t.Context(), deletion); err != nil || !removal.Deleted() {
			t.Fatalf("removal = %+v, %v", removal, err)
		}
		waitApplied(t, rt, gatewayState{auth: auth})
	})
}
