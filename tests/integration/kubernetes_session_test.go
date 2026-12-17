//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/reconcile"
	kubernetesruntime "github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/store/common/db"
	workerapp "github.com/lablup/backend.ai/internal/worker/app"
)

// These tests run sessions on a Kubernetes cluster through the manager API (BEP-1099). The
// manager and the worker run in this process on a test database (TEST_DATABASE_URL). The
// cluster is the kind cluster of scripts/k8s-local.sh; its address, CA certificate and token are
// the output of `scripts/k8s-local.sh env`, passed as BAI_K8S_API_SERVER, BAI_K8S_CA_CERT_BASE64
// and BAI_K8S_TOKEN. The test skips without them.

const (
	envK8sAPIServer = "BAI_K8S_API_SERVER"
	envK8sCA        = "BAI_K8S_CA_CERT_BASE64"
	envK8sToken     = "BAI_K8S_TOKEN"
	// envK8sKubeconfig is the kubeconfig of the cluster, for the commands run in a kernel.
	envK8sKubeconfig = "BAI_K8S_KUBECONFIG"
	// envK8sImage names the kernel image of the sessions; the cluster must be able to pull it
	// (or hold it, see `kind load docker-image`). It must keep running without arguments.
	envK8sImage = "BAI_K8S_IMAGE"

	k8sNamespace    = "bai-kernel"
	k8sNodePool     = "backend.ai/node-pool=kernel"
	defaultK8sImage = "registry.k8s.io/pause:3.10"
	// k8sWait bounds a wait for the cluster: the image pull and the kubelet are slow.
	k8sWait = 40 * time.Second
	// sessionWaitTimeout is how long a session may stay in preparing or creating.
	sessionWaitTimeout = 20 * time.Second
	nodeInterval       = time.Second
)

// cluster is the access to the local Kubernetes cluster.
type cluster struct {
	api, ca, token, image string
	// arch is the Backend.AI name of the architecture of the nodes of the pool.
	arch string
	kube kubernetes.Interface
}

func clusterFromEnv(t *testing.T) cluster {
	t.Helper()
	c := cluster{api: os.Getenv(envK8sAPIServer), ca: os.Getenv(envK8sCA), token: os.Getenv(envK8sToken), image: os.Getenv(envK8sImage)}
	if c.api == "" || c.ca == "" || c.token == "" {
		t.Skipf("%s, %s and %s are not set (scripts/k8s-local.sh env)", envK8sAPIServer, envK8sCA, envK8sToken)
	}
	if c.image == "" {
		c.image = defaultK8sImage
	}
	caPEM, err := base64.StdEncoding.DecodeString(c.ca)
	if err != nil {
		t.Fatalf("%s is not base64: %v", envK8sCA, err)
	}
	c.ca = string(caPEM)
	c.kube, err = kubernetes.NewForConfig(&rest.Config{
		Host: c.api, BearerToken: c.token, TLSClientConfig: rest.TLSClientConfig{CAData: caPEM},
	})
	if err != nil {
		t.Fatal(err)
	}
	label, value, _ := strings.Cut(k8sNodePool, "=")
	nodes, err := c.kube.CoreV1().Nodes().List(t.Context(), metav1.ListOptions{LabelSelector: label + "=" + value})
	if err != nil || len(nodes.Items) == 0 {
		t.Fatalf("list the nodes of the pool %s: %v (%d nodes)", k8sNodePool, err, len(nodes.Items))
	}
	c.arch = kubernetesruntime.BackendArch(nodes.Items[0].Status.NodeInfo.Architecture)
	return c
}

// switchAuth makes every request the superadmin it holds; the test swaps it for the first user
// it creates, which the rows of the later requests refer to.
type switchAuth struct{ admin atomic.Pointer[entity.UserID] }

func (a *switchAuth) set(id entity.UserID) { a.admin.Store(&id) }

func (a *switchAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if r.Header.Get("Authorization") != "Bearer admin" {
		return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
	}
	return requestctx.ActorUser{ID: *a.admin.Load(), Role: rbac.Superadmin}, nil
}

// world is a manager and a worker on a fresh database with an execution environment of the
// cluster, a project, a user and an image.
type world struct {
	t       *testing.T
	pool    *pgxpool.Pool
	api     string
	cluster cluster
	project string
	user    string
	image   string
	group   string
}

// startWorkerEnvs runs a worker that builds the registered execution environments.
func startWorkerEnvs(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	c, err := workerapp.Options{
		Postgres:           db.Options{URL: dbtest.URL(t, pool)},
		Holder:             "worker-k8s",
		LeaseTTL:           testLeaseTTL,
		AcquireDelay:       50 * time.Millisecond,
		Machine:            reconcile.Options{PollInterval: time.Second},
		SessionWaitTimeout: sessionWaitTimeout,
		Environments:       &workerapp.EnvironmentsOptions{SyncInterval: time.Second, NodeInterval: nodeInterval},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := workerapp.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := w.Stop(ctx); err != nil {
			t.Errorf("stop the worker: %v", err)
		}
	})
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// send calls the API as the superadmin and fails the test unless the status is want.
func (w *world) send(method, path, body string, want int) map[string]any {
	w.t.Helper()
	status, out := call(w.t, method, w.api+path, body)
	if status != want {
		w.t.Fatalf("%s %s: %d, want %d: %v", method, path, status, want, out)
	}
	return out
}

func idOf(t *testing.T, m map[string]any) string {
	t.Helper()
	id, _ := m["id"].(string)
	if id == "" {
		t.Fatalf("no id in %v", m)
	}
	return id
}

func newWorld(t *testing.T) *world {
	t.Helper()
	c := clusterFromEnv(t)
	pool := dbtest.New(t)
	auth := &switchAuth{}
	auth.set(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())))
	w := &world{t: t, pool: pool, cluster: c, api: startManagerWith(t, pool, auth)}

	domain := idOf(t, w.send(http.MethodPost, "/domains", `{"name":"default"}`, http.StatusCreated))
	policy := idOf(t, w.send(http.MethodPost, "/resource-policies", `{"name":"default","total_resource_slots":[],"default_for_unspecified":"unlimited"}`, http.StatusCreated))
	storage := idOf(t, w.send(http.MethodPost, "/storage-policies", `{"name":"default"}`, http.StatusCreated))
	admin := idOf(t, w.send(http.MethodPost, "/users", fmt.Sprintf(`{"domain_id":%q,"username":"admin","email":"admin@example.com","password":"Passw0rd!x","role":"superadmin","resource_policy_id":%q,"storage_policy_id":%q}`, domain, policy, storage), http.StatusCreated))
	auth.set(entity.NewID[entity.UserKind](uuid.MustParse(admin)))
	for _, slot := range []string{`{"slot_name":"cpu","slot_type":"count"}`, `{"slot_name":"mem","slot_type":"bytes"}`, `{"slot_name":"cuda.device","slot_type":"count"}`} {
		w.send(http.MethodPost, "/resource-slot-types", slot, http.StatusCreated)
	}
	w.group = idOf(t, w.send(http.MethodPost, "/resource-groups", `{"name":"default","is_default":true}`, http.StatusCreated))
	w.project = idOf(t, w.send(http.MethodPost, "/projects", fmt.Sprintf(`{"domain_id":%q,"name":"default"}`, domain), http.StatusCreated))

	w.send(http.MethodPost, "/domain-resource-groups/link", fmt.Sprintf(`{"domain_id":%q,"resource_group_id":%q}`, domain, w.group), http.StatusOK)
	w.send(http.MethodPost, "/project-resource-groups/link", fmt.Sprintf(`{"project_id":%q,"resource_group_id":%q}`, w.project, w.group), http.StatusOK)
	w.user = idOf(t, w.send(http.MethodPost, "/users", fmt.Sprintf(`{"domain_id":%q,"username":"alice","email":"alice@example.com","password":"Passw0rd!x","project_ids":[%q],"resource_policy_id":%q,"storage_policy_id":%q}`, domain, w.project, policy, storage), http.StatusCreated))
	w.send(http.MethodPost, "/user-resource-groups/link", fmt.Sprintf(`{"user_id":%q,"resource_group_id":%q}`, w.user, w.group), http.StatusOK)

	cred := idOf(t, w.send(http.MethodPost, "/credentials", fmt.Sprintf(`{"name":"k8s","type":"token","secret":{"token":%q}}`, c.token), http.StatusCreated))
	env, err := json.Marshal(map[string]any{
		"name": "local", "kind": "kubernetes", "resource_group_id": w.group, "api_address": c.api, "ca_bundle": c.ca,
		"credential_id": cred, "namespace": k8sNamespace, "node_pool_label": k8sNodePool,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.send(http.MethodPost, "/execution-environments", string(env), http.StatusCreated)

	w.image = w.addImage(c.image)
	startWorkerEnvs(t, pool)
	return w
}

// addImage inserts an image row of the name.
func (w *world) addImage(name string) string {
	w.t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(w.t.Context(), w.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(w.t.Context(), `SET LOCAL session_replication_role = replica`)
		if err != nil {
			return err
		}
		_, err = tx.Exec(w.t.Context(), `INSERT INTO images (id, name, image, tag, registry, namespace_id, architecture, config_digest, size_bytes, type, labels)
			VALUES (@id, @name, @name, 'x', 'r', gen_random_uuid(), @arch, repeat('a', 72), 1, 'COMPUTE', '{}')`,
			pgx.NamedArgs{"id": id, "name": name, "arch": w.cluster.arch})
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return id.String()
}

// waitState waits until the entity at path has the state want.
func (w *world) waitState(path, want string) {
	w.t.Helper()
	var last map[string]any
	waitUntil(w.t, path+" to be "+want, k8sWait, func() bool {
		_, last = call(w.t, http.MethodGet, w.api+path, "")
		return last["state"] == want
	})
}

// waitSession waits until the state of the session is one of want and returns the session.
func (w *world) waitSession(id string, want ...string) map[string]any {
	w.t.Helper()
	var last map[string]any
	waitUntil(w.t, "session "+id+" to be one of "+strings.Join(want, ", "), k8sWait, func() bool {
		_, last = call(w.t, http.MethodGet, w.api+"/sessions/"+id, "")
		state, _ := last["state"].(string)
		return slices.Contains(want, state)
	})
	return last
}

// sessionBody is the body of a session of the given name, image and number of kernels.
func (w *world) sessionBody(name, image string, kernels int) string {
	return fmt.Sprintf(`{"project_id":%q,"user_id":%q,"name":%q,"image_id":%q,"cluster_size":%d,"resources":[{"slot_name":"cpu","quantity":"0.1"},{"slot_name":"mem","quantity":"67108864"}]}`,
		w.project, w.user, name, image, kernels)
}

// objects returns the names of the Pods and Secrets of the session in the kernel namespace, by
// the management label. The Service belongs to the network, not to the session.
func (w *world) objects(session string) []string {
	w.t.Helper()
	sel := metav1.ListOptions{LabelSelector: "backend.ai/session-id=" + session}
	kube := w.cluster.kube
	var out []string
	pods, err := kube.CoreV1().Pods(k8sNamespace).List(w.t.Context(), sel)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, o := range pods.Items {
		out = append(out, "pod/"+o.Name)
	}
	secrets, err := kube.CoreV1().Secrets(k8sNamespace).List(w.t.Context(), sel)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, o := range secrets.Items {
		out = append(out, "secret/"+o.Name)
	}
	return out
}

// cleanupSession deletes what a failed test leaves of the session in the cluster, by the
// management label.
func (w *world) cleanupSession(id string) {
	w.t.Cleanup(func() {
		ctx := context.WithoutCancel(w.t.Context())
		sel := metav1.ListOptions{LabelSelector: "backend.ai/session-id=" + id}
		core := w.cluster.kube.CoreV1()
		_ = core.Pods(k8sNamespace).DeleteCollection(ctx, metav1.DeleteOptions{}, sel)
		if secrets, err := core.Secrets(k8sNamespace).List(ctx, sel); err == nil {
			for _, o := range secrets.Items {
				_ = core.Secrets(k8sNamespace).Delete(ctx, o.Name, metav1.DeleteOptions{})
			}
		}
		if services, err := core.Services(k8sNamespace).List(ctx, sel); err == nil {
			for _, o := range services.Items {
				_ = core.Services(k8sNamespace).Delete(ctx, o.Name, metav1.DeleteOptions{})
			}
		}
	})
}

// requireExec skips the test unless a command can run in a kernel: kubectl, the kubeconfig
// scripts/k8s-local.sh writes (BAI_K8S_KUBECONFIG) and an image that has nslookup, not the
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
		t.Skipf("%s must name an image with nslookup, not the default %s", envK8sImage, defaultK8sImage)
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
	w.cleanupSession(id)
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
	w.waitState("/networks/"+network, "ready")
	body := strings.Replace(w.sessionBody("multi", w.image, 2), `{"project_id"`, fmt.Sprintf(`{"network_id":%q,"project_id"`, network), 1)
	id := idOf(t, w.send(http.MethodPost, "/sessions", body, http.StatusCreated))
	w.cleanupSession(id)
	service := "n-" + network
	t.Cleanup(func() {
		_ = w.cluster.kube.CoreV1().Services(k8sNamespace).Delete(context.WithoutCancel(t.Context()), service, metav1.DeleteOptions{})
	})
	w.waitSession(id, "running")
	pods, err := w.cluster.kube.CoreV1().Pods(k8sNamespace).List(t.Context(), metav1.ListOptions{LabelSelector: "backend.ai/session-id=" + id})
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
	w.cleanupSession(id)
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

// waitUntilNone waits until the session has no object in the kernel namespace.
func (w *world) waitUntilNone(session string) {
	w.t.Helper()
	var left []string
	waitUntil(w.t, "the objects of the session to be deleted", k8sWait, func() bool {
		left = w.objects(session)
		return len(left) == 0
	})
}
