//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	resourcev1 "k8s.io/api/resource/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// These tests run sessions on a Kubernetes cluster through the manager API (BEP-1099). The
// manager and the worker run in this process on a test database (TEST_DATABASE_URL). The
// cluster is the kind cluster of scripts/k8s-local.sh; its address, CA certificate and token are
// the output of `scripts/k8s-local.sh env`, passed as BAI_K8S_API_SERVER, BAI_K8S_CA_CERT_BASE64
// and BAI_K8S_TOKEN. The test skips without them. The world they run in is world_test.go.

// requireExec skips the test unless a command can run in a kernel: kubectl, the kubeconfig
// scripts/k8s-local.sh writes (BAI_K8S_KUBECONFIG) and an image that has sh and nslookup, not the
// default pause image.
func requireExec(t *testing.T) {
	t.Helper()
	if os.Getenv(envK8sKubeconfig) == "" {
		t.Skipf("%s is not set", envK8sKubeconfig)
	}
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("kubectl is not on the PATH")
	}
	if img := os.Getenv(envK8sImage); img == "" || img == defaultK8sImage {
		t.Skipf("%s must name an image with sh and nslookup, not the default %s", envK8sImage, defaultK8sImage)
	}
}

// exec runs a command in the container of a kernel Pod with kubectl and returns its output.
func (w *world) exec(pod string, cmd ...string) (string, error) {
	w.t.Helper()
	args := append([]string{"--kubeconfig", os.Getenv(envK8sKubeconfig), "-n", k8sNamespace, "exec", pod, "-c", "kernel", "--"}, cmd...)
	out, err := exec.CommandContext(w.t.Context(), "kubectl", args...).CombinedOutput()
	return string(out), err
}

func TestKubernetesSessionRunsAndTerminates(t *testing.T) {
	w := newWorld(t)
	id := idOf(t, w.send(http.MethodPost, "/sessions", w.sessionBody("one", w.image, 1), http.StatusCreated))
	w.track(id)
	w.waitSession(id, "running")
	if got := w.objects(id); len(got) == 0 || !slices.ContainsFunc(got, func(o string) bool { return strings.HasPrefix(o, "pod/") }) {
		t.Fatalf("objects of the running session = %v, want a kernel Pod", got)
	}
	w.send(http.MethodPost, "/sessions/"+id+"/terminate", `{}`, http.StatusAccepted)
	w.waitSession(id, "terminated")
	w.waitUntilNone(id)
}

func TestKubernetesKernelsOfASessionReachEachOtherByTheServiceName(t *testing.T) {
	requireExec(t)
	w := newWorld(t)
	network := idOf(t, w.send(http.MethodPost, "/networks", fmt.Sprintf(`{"project_id":%q,"name":"net"}`, w.project), http.StatusAccepted))
	w.trackNetwork(network)
	w.waitState("/networks/"+network, "ready")
	body := strings.Replace(w.sessionBody("multi", w.image, 2), `{"project_id"`, fmt.Sprintf(`{"network_id":%q,"project_id"`, network), 1)
	id := idOf(t, w.send(http.MethodPost, "/sessions", body, http.StatusCreated))
	w.track(id)
	service := "n-" + network
	w.waitSession(id, "running")
	pods, err := w.cluster.kube.CoreV1().Pods(k8sNamespace).List(t.Context(), metav1.ListOptions{LabelSelector: labelSession + "=" + id})
	if err != nil {
		t.Fatal(err)
	}
	if len(pods.Items) != 2 {
		t.Fatalf("pods = %d, want 2", len(pods.Items))
	}
	a, b := pods.Items[0], pods.Items[1]
	if a.Spec.Subdomain == "" || a.Spec.Subdomain != b.Spec.Subdomain {
		t.Fatalf("subdomains = %q, %q, want the same headless Service", a.Spec.Subdomain, b.Spec.Subdomain)
	}
	// The peer is reached as <hostname>.<service>, which only a headless Service with the
	// subdomain of the Pods resolves.
	peer := b.Spec.Hostname + "." + b.Spec.Subdomain + "." + k8sNamespace + ".svc.cluster.local"
	var out string
	waitUntil(t, "the peer to resolve", k8sWait, func() bool {
		out, err = w.exec(a.Name, "nslookup", peer)
		return err == nil && strings.Contains(out, b.Status.PodIP)
	})
	if err != nil || !strings.Contains(out, b.Status.PodIP) {
		t.Fatalf("nslookup %s from %s: %v\n%s\nwant the address %s", peer, a.Name, err, out, b.Status.PodIP)
	}
	w.send(http.MethodPost, "/sessions/"+id+"/terminate", `{}`, http.StatusAccepted)
	w.waitSession(id, "terminated")
	w.waitUntilNone(id)
	w.send(http.MethodPost, "/networks/"+network+"/purge", "", http.StatusAccepted)
	waitUntil(t, "the headless Service to be deleted", k8sWait, func() bool {
		_, err := w.cluster.kube.CoreV1().Services(k8sNamespace).Get(t.Context(), service, metav1.GetOptions{})
		return apierrors.IsNotFound(err)
	})
}

func TestKubernetesSessionOfAnImageThatCannotBePulledEnds(t *testing.T) {
	w := newWorld(t)
	bad := w.addImage("registry.k8s.io/pause:no-such-tag")
	id := idOf(t, w.send(http.MethodPost, "/sessions", w.sessionBody("bad", bad, 1), http.StatusCreated))
	w.track(id)
	got := w.waitSession(id, "terminated", "cancelled")
	if got["result"] != "failure" {
		t.Errorf("result = %v, want failure", got["result"])
	}
	var reason string
	err := w.pool.QueryRow(t.Context(), `SELECT COALESCE(message, '') FROM transition_history WHERE target_id = $1 AND error_code = 'start_timeout'`, id).Scan(&reason)
	if err != nil || !strings.Contains(reason, "ImagePull") {
		t.Errorf("the reason of the failure = %q (%v), want the image pull wait reason", reason, err)
	}
	w.waitUntilNone(id)
}

// gpuSessionBody is sessionBody with the GPU slot of the request added.
func (w *world) gpuSessionBody(name, slot, quantity string) string {
	body := w.sessionBody(name, w.image, 1)
	return strings.Replace(body, `"resources":[`, fmt.Sprintf(`"resources":[{"slot_name":%q,"quantity":%q},`, slot, quantity), 1)
}

// claimOf returns the only ResourceClaim of the session.
func (w *world) claimOf(session string) resourcev1.ResourceClaim {
	w.t.Helper()
	claims, err := w.cluster.kube.ResourceV1().ResourceClaims(k8sNamespace).List(w.t.Context(), metav1.ListOptions{LabelSelector: labelSession + "=" + session})
	if err != nil || len(claims.Items) != 1 {
		w.t.Fatalf("claims of the session = %d, %v, want 1", len(claims.Items), err)
	}
	return claims.Items[0]
}

// reservedMemory is the cuda.mem the kernels of the session hold, reserved or used, in bytes.
func (w *world) reservedMemory(session string) string {
	w.t.Helper()
	var reserved string
	err := w.pool.QueryRow(w.t.Context(), `SELECT COALESCE(sum(a.reserved + a.used), 0)::bigint::text FROM resource_allocations a
		JOIN kernels k ON k.id = a.kernel_id JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
		WHERE k.session_id = $1 AND t.slot_name = 'cuda.mem'`, session).Scan(&reserved)
	if err != nil {
		w.t.Fatal(err)
	}
	return reserved
}

// A session of cuda.shares runs on the fake GPU with a claim of the memory of one device.
func TestKubernetesSessionOfGPUSharesRuns(t *testing.T) {
	w := newWorld(t)
	id := idOf(t, w.send(http.MethodPost, "/sessions", w.gpuSessionBody("shares", "cuda.shares", "1"), http.StatusCreated))
	w.track(id)
	w.waitSession(id, "running")
	exact := w.claimOf(id).Spec.Devices.Requests[0].Exactly
	if exact == nil || exact.Count != 1 || exact.Capacity == nil {
		t.Fatalf("request = %+v, want one device with a capacity request", exact)
	}
	want := resource.MustParse("2Gi")
	if got := exact.Capacity.Requests["memory"]; got.Cmp(want) != 0 {
		t.Errorf("memory requested = %s, want 2Gi, the default unit of one share", got.String())
	}
	if got := w.reservedMemory(id); got != "2147483648" {
		t.Errorf("reserved cuda.mem = %s, want 2147483648", got)
	}
	w.send(http.MethodPost, "/sessions/"+id+"/terminate", `{}`, http.StatusAccepted)
	w.waitSession(id, "terminated")
	w.waitUntilNone(id)
}

// A session of cuda.device takes a whole device: an ExactCount claim that asks for the whole
// memory of the device, and that memory as its cuda.mem.
func TestKubernetesSessionOfAWholeGPURuns(t *testing.T) {
	w := newWorld(t)
	id := idOf(t, w.send(http.MethodPost, "/sessions", w.gpuSessionBody("device", "cuda.device", "1"), http.StatusCreated))
	w.track(id)
	w.waitSession(id, "running")
	exact := w.claimOf(id).Spec.Devices.Requests[0].Exactly
	if exact == nil || exact.Count != 1 || exact.Capacity == nil {
		t.Fatalf("request = %+v, want one whole device with a capacity request", exact)
	}
	if mem := exact.Capacity.Requests["memory"]; mem.Value() != 80<<30 {
		t.Errorf("memory requested = %s, want the 80Gi of the device", mem.String())
	}
	if got := w.reservedMemory(id); got != "85899345920" {
		t.Errorf("reserved cuda.mem = %s, want 85899345920, the 80Gi of the device", got)
	}
	w.send(http.MethodPost, "/sessions/"+id+"/terminate", `{}`, http.StatusAccepted)
	w.waitSession(id, "terminated")
	w.waitUntilNone(id)
}
