//go:build integration

package integration

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	managerapp "github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/reconcile"
	kubernetesruntime "github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workerstorageproxy "github.com/lablup/backend.ai/internal/store/worker/storageproxy"
	workerapp "github.com/lablup/backend.ai/internal/worker/app"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// The world of a test is a manager and a worker in this process on a fresh database with a
// domain, a project and a user. Its runtime is the kind cluster of scripts/k8s-local.sh (BEP-1099)
// or the in-memory fake runtime, and its vfolders are on the Storage Proxy of the same script
// (BEP-1100) or on the fake one.

const (
	envK8sAPIServer = "BAI_K8S_API_SERVER"
	envK8sCA        = "BAI_K8S_CA_CERT_BASE64"
	envK8sToken     = "BAI_K8S_TOKEN"
	// envK8sKubeconfig is the kubeconfig of the cluster, for the commands run in a kernel.
	envK8sKubeconfig = "BAI_K8S_KUBECONFIG"
	// envK8sImage names the kernel image of the sessions; the cluster must be able to pull it
	// (or hold it, see `kind load docker-image`). It must keep running without arguments.
	envK8sImage = "BAI_K8S_IMAGE"

	// The Storage Proxy of `scripts/k8s-local.sh proxy-up`, printed by its env and proxy-env.
	envProxyAPI = "BAI_STORAGE_PROXY_API"
	// envSeedDir is the seeds/manager directory where the tests run outside the repository.
	envSeedDir        = "BAI_SEED_DIR"
	envProxyID        = "BAI_STORAGE_PROXY_ID"
	envProxyToken     = "BAI_STORAGE_PROXY_TOKEN"
	envProxyKey       = "BAI_STORAGE_PROXY_WORKER_KEY_BASE64"
	envProxyUID       = "BAI_STORAGE_PROXY_UID"
	envStorageVolume  = "BAI_STORAGE_VOLUME_NAME"
	envStorageVolID   = "BAI_STORAGE_VOLUME_ID"
	envStorageVolDir  = "BAI_STORAGE_VOLUME_DIR"
	envStorageDataGID = "BAI_STORAGE_DATA_GID"

	k8sNamespace    = "bai-kernel"
	k8sNodePool     = "backend.ai/node-pool=kernel"
	defaultK8sImage = "registry.k8s.io/pause:3.10"
	// k8sWait bounds a wait for the cluster: the image pull and the kubelet are slow.
	k8sWait = 40 * time.Second
	// sessionWaitTimeout is how long a session may stay in preparing or creating.
	sessionWaitTimeout = 20 * time.Second
	nodeInterval       = time.Second
	// cleanupWithin bounds the deletion of the objects a test leaves in the cluster.
	cleanupWithin = 30 * time.Second
	// labelSession is the label of the objects of a session in the cluster.
	labelSession = kubernetesruntime.LabelSession
)

// cluster is the access to the local Kubernetes cluster.
type cluster struct {
	api, ca, token, image string
	// arch is the Backend.AI name of the architecture of the nodes of the pool.
	arch string
	kube kubernetes.Interface
}

func clusterFromEnv(t *testing.T) *cluster {
	t.Helper()
	c := &cluster{api: os.Getenv(envK8sAPIServer), ca: os.Getenv(envK8sCA), token: os.Getenv(envK8sToken), image: os.Getenv(envK8sImage)}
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
	if err != nil {
		t.Fatalf("list the nodes of the pool %s: %v", k8sNodePool, err)
	}
	if len(nodes.Items) == 0 {
		t.Fatalf("no node carries the label %s", k8sNodePool)
	}
	c.arch = kubernetesruntime.BackendArch(nodes.Items[0].Status.NodeInfo.Architecture)
	return c
}

// storage is the Storage Proxy of scripts/k8s-local.sh and the directory of its volume, which is
// the host directory the PV of the cluster points to.
type storage struct {
	api, id, token string
	key            []byte
	uid            uint32
	// proxies and encryption are the config of the first worker, which a restarted worker
	// reuses: the worker key is stored once, encrypted with that key.
	proxies    *workerapp.StorageProxies
	encryption secretcol.Config
	// name is the name of the volume in the Storage Proxy and of its row; volume is the id of the
	// row, which names the PVC of the volume (bai-volume-<id>).
	name   string
	volume uuid.UUID
	// dir is the host directory of the root of the volume.
	dir string
	gid int
}

func storageFromEnv(t *testing.T) *storage {
	t.Helper()
	get := func(name string) string {
		v := os.Getenv(name)
		if v == "" {
			t.Skipf("%s is not set (scripts/k8s-local.sh proxy-up, proxy-env)", name)
		}
		return v
	}
	s := &storage{api: get(envProxyAPI), token: get(envProxyToken), name: get(envStorageVolume), dir: get(envStorageVolDir)}
	var err error
	if s.id = get(envProxyID); uuid.Validate(s.id) != nil {
		t.Fatalf("%s is not a UUID: %s", envProxyID, s.id)
	}
	if s.key, err = base64.StdEncoding.DecodeString(get(envProxyKey)); err != nil {
		t.Fatalf("%s is not base64: %v", envProxyKey, err)
	}
	if s.volume, err = uuid.Parse(get(envStorageVolID)); err != nil {
		t.Fatalf("%s: %v", envStorageVolID, err)
	}
	uid, err := strconv.ParseUint(get(envProxyUID), 10, 32)
	if err != nil {
		t.Fatalf("%s: %v", envProxyUID, err)
	}
	s.uid = uint32(uid)
	if s.gid, err = strconv.Atoi(get(envStorageDataGID)); err != nil {
		t.Fatalf("%s: %v", envStorageDataGID, err)
	}
	return s
}

// switchAuth makes a request with the token `admin` the superadmin it holds; the test swaps it
// for the first user it creates, which the rows of the later requests refer to. A token added
// with addUser is that user.
type switchAuth struct {
	admin atomic.Pointer[entity.UserID]
	users sync.Map
}

func (a *switchAuth) set(id entity.UserID) { a.admin.Store(&id) }

// addUser makes the token authenticate as the user.
func (a *switchAuth) addUser(token string, user requestctx.ActorUser) { a.users.Store(token, user) }

func (a *switchAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "admin" {
		return requestctx.ActorUser{ID: *a.admin.Load(), Role: rbac.Superadmin}, nil
	}
	if u, ok := a.users.Load(token); ok {
		return u.(requestctx.ActorUser), nil
	}
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
}

// runtimeKind is the runtime a world runs its sessions on.
type runtimeKind int

const (
	// noRuntime has no execution environment: the world has no session.
	noRuntime runtimeKind = iota
	// fakeRuntime keeps the kernels in memory.
	fakeRuntime
	// kubernetesRuntime is the kind cluster.
	kubernetesRuntime
)

// worldOptions say what a world has. A Kubernetes world needs the cluster of scripts/k8s-local.sh
// and a storage world needs its Storage Proxy; the test skips without it.
type worldOptions struct {
	runtime runtimeKind
	storage bool
	// noWorker starts no worker; the test starts it with startWorker.
	noWorker bool
	// rolePresets loads the role presets of seeds/manager before the first scope is made, so
	// a user that is not the superadmin holds the roles of an installed manager.
	rolePresets bool
}

// world is a manager and a worker on a fresh database with an execution environment of the
// runtime, a project, a user and an image.
type world struct {
	t       *testing.T
	pool    *pgxpool.Pool
	api     string
	cluster *cluster
	storage *storage
	project string
	user    string
	image   string
	group   string
	// volume is the id of the storage volume row of the Storage Proxy volume.
	volume string
	// domain, policy and storagePolicy are the domain of the world and the policies of its users.
	domain, policy, storagePolicy string

	auth   *switchAuth
	opts   worldOptions
	worker *workerapp.Worker

	mu       sync.Mutex
	sessions []string
	networks []string
}

// fakeFactory builds the fake environments with the node and the capacity a session needs.
type fakeFactory struct{}

func (fakeFactory) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

func (fakeFactory) Build(_ context.Context, reg executionenvironment.Registration) (environment.Environment, error) {
	e := environment.NewFakeEnvironment(reg.Name)
	e.SetNodes(agent.Report{
		Name: executionenvironment.ClusterAgentName(reg.Name, "local"), Status: agent.StatusAlive,
		Architecture: environment.FakeArchitecture, Version: environment.FakeVersion,
		Capacities: []agent.Capacity{{SlotName: "cpu", Capacity: "8"}, {SlotName: "mem", Capacity: "17179869184"}, {SlotName: "cuda.device", Capacity: "0"}},
	})
	return e, nil
}

// startWorldWorker runs a worker that builds the registered execution environments and, with a
// Storage Proxy, makes the folders of the vfolders on it. The worker key of the Storage Proxy is
// stored encrypted under a key only this worker has.
func startWorldWorker(t *testing.T, pool *pgxpool.Pool, o worldOptions, s *storage) *workerapp.Worker {
	t.Helper()
	opts := workerapp.Options{
		Postgres:           db.Options{URL: dbtest.URL(t, pool)},
		Holder:             "worker-it",
		LeaseTTL:           testLeaseTTL,
		AcquireDelay:       50 * time.Millisecond,
		Machine:            reconcile.Options{PollInterval: time.Second},
		SessionWaitTimeout: sessionWaitTimeout,
	}
	if o.runtime != noRuntime {
		opts.Environments = &workerapp.EnvironmentsOptions{SyncInterval: time.Second, NodeInterval: nodeInterval}
	}
	if o.runtime == fakeRuntime {
		opts.Environments.Factories = []environment.Factory{fakeFactory{}}
	}
	if s != nil {
		opts.StorageProxies, opts.StorageProxyKeyEncryption = s.workerConfig(t, pool)
	}
	c, err := opts.Complete()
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
	return w
}

// workerConfig returns the Storage Proxies section of the config of the worker and the key
// encryption keys of the worker keys, and stores the worker key as the version 1 of the Storage
// Proxy.
func (s *storage) workerConfig(t *testing.T, pool *pgxpool.Pool) (workerapp.StorageProxies, secretcol.Config) {
	t.Helper()
	if s.proxies != nil {
		return *s.proxies, s.encryption
	}
	kek := make([]byte, secret.KeySize)
	if _, err := rand.Read(kek); err != nil {
		t.Fatal(err)
	}
	encryption := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider: &secret.ConfigProviderOptions{
			ActiveKeyID: "test", Keys: map[string]string{"test": base64.StdEncoding.EncodeToString(kek)},
		},
	}
	keys, err := encryption.Pool()
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerstorageproxy.New(pool, keys)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.MustParse(s.id)
	if created, err := store.InsertWorkerKey(t.Context(), id, 1, s.key); err != nil || !created {
		t.Fatalf("store the worker key: created %v, %v", created, err)
	}
	s.proxies = &workerapp.StorageProxies{Proxies: map[string]workerapp.StorageProxyEntry{
		"local": {ID: id, API: s.api, ComponentToken: s.token, RequesterUID: s.uid, Volumes: []string{s.name}},
	}}
	s.encryption = encryption
	return *s.proxies, encryption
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

func newWorld(t *testing.T) *world { return newWorldWith(t, worldOptions{runtime: kubernetesRuntime}) }

func newWorldWith(t *testing.T, o worldOptions) *world {
	t.Helper()
	var c *cluster
	if o.runtime == kubernetesRuntime {
		c = clusterFromEnv(t)
	}
	var s *storage
	if o.storage {
		s = storageFromEnv(t)
	}
	pool := dbtest.New(t)
	if o.rolePresets {
		dir := cmp.Or(os.Getenv(envSeedDir), "../../seeds/manager")
		if code := managerapp.SeedMain([]string{"apply", dir, "--postgres-url", dbtest.URL(t, pool)}); code != 0 {
			t.Fatalf("seed the role presets: exit %d", code)
		}
	}
	auth := &switchAuth{}
	auth.set(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())))
	w := &world{t: t, pool: pool, cluster: c, storage: s, api: startManagerWith(t, pool, auth), auth: auth, opts: o}
	if c != nil {
		// Registered before the worker starts, so it runs after the worker stops (cleanups run in
		// the reverse order): a running worker could make a deleted object again.
		t.Cleanup(w.deleteObjects)
	}

	domain := idOf(t, w.send(http.MethodPost, "/domains", `{"name":"default"}`, http.StatusCreated))
	policy := idOf(t, w.send(http.MethodPost, "/resource-policies", `{"name":"default","total_resource_slots":[],"default_for_unspecified":"unlimited"}`, http.StatusCreated))
	storagePolicy := idOf(t, w.send(http.MethodPost, "/storage-policies", `{"name":"default","permissions":["create","delete","mount_in_session"]}`, http.StatusCreated))
	w.domain, w.policy, w.storagePolicy = domain, policy, storagePolicy
	admin := idOf(t, w.send(http.MethodPost, "/users", fmt.Sprintf(`{"domain_id":%q,"username":"admin","email":"admin@example.com","password":"Passw0rd!x","role":"superadmin","resource_policy_id":%q,"storage_policy_id":%q}`, domain, policy, storagePolicy), http.StatusCreated))
	auth.set(entity.NewID[entity.UserKind](uuid.MustParse(admin)))
	for _, slot := range []string{`{"slot_name":"cpu","slot_type":"count"}`, `{"slot_name":"mem","slot_type":"bytes"}`, `{"slot_name":"cuda.device","slot_type":"count"}`} {
		w.send(http.MethodPost, "/resource-slot-types", slot, http.StatusCreated)
	}
	w.group = idOf(t, w.send(http.MethodPost, "/resource-groups", `{"name":"default","is_default":true}`, http.StatusCreated))
	w.project = idOf(t, w.send(http.MethodPost, "/projects", fmt.Sprintf(`{"domain_id":%q,"name":"default"}`, domain), http.StatusCreated))

	w.send(http.MethodPost, "/domain-resource-groups/link", fmt.Sprintf(`{"domain_id":%q,"resource_group_id":%q}`, domain, w.group), http.StatusOK)
	w.send(http.MethodPost, "/project-resource-groups/link", fmt.Sprintf(`{"project_id":%q,"resource_group_id":%q}`, w.project, w.group), http.StatusOK)
	w.user = idOf(t, w.send(http.MethodPost, "/users", fmt.Sprintf(`{"domain_id":%q,"username":"alice","email":"alice@example.com","password":"Passw0rd!x","project_ids":[%q],"resource_policy_id":%q,"storage_policy_id":%q}`, domain, w.project, policy, storagePolicy), http.StatusCreated))
	w.send(http.MethodPost, "/user-resource-groups/link", fmt.Sprintf(`{"user_id":%q,"resource_group_id":%q}`, w.user, w.group), http.StatusOK)

	if s != nil {
		// A service declares a volume; the row stands for the volume of the Storage Proxy. Its id
		// names the PVC of the cluster.
		_, err := pool.Exec(t.Context(), `INSERT INTO storage_volumes (id, name) VALUES ($1, $2)`, s.volume, s.name)
		if err != nil {
			t.Fatal(err)
		}
		w.volume = s.volume.String()
	}
	switch o.runtime {
	case kubernetesRuntime:
		w.addKubernetesEnvironment()
		w.image = w.addImage(c.image)
	case fakeRuntime:
		w.send(http.MethodPost, "/execution-environments", fmt.Sprintf(`{"name":"local","kind":"fake","resource_group_id":%q}`, w.group), http.StatusCreated)
		w.image = w.addImage("fake/image:1")
	case noRuntime:
	}
	if !o.noWorker {
		w.worker = startWorldWorker(t, pool, o, s)
	}
	return w
}

// addKubernetesEnvironment registers the cluster as the execution environment of the resource
// group, with the data gid of the Storage Proxy when the world has one.
func (w *world) addKubernetesEnvironment() {
	w.t.Helper()
	c := w.cluster
	cred := idOf(w.t, w.send(http.MethodPost, "/credentials", fmt.Sprintf(`{"name":"k8s","type":"token","secret":{"token":%q}}`, c.token), http.StatusCreated))
	body := map[string]any{
		"name": "local", "kind": "kubernetes", "resource_group_id": w.group, "api_address": c.api, "ca_bundle": c.ca,
		"credential_id": cred, "namespace": k8sNamespace, "node_pool_label": k8sNodePool,
	}
	if w.storage != nil {
		body["data_gid"] = w.storage.gid
	}
	env, err := json.Marshal(body)
	if err != nil {
		w.t.Fatal(err)
	}
	w.send(http.MethodPost, "/execution-environments", string(env), http.StatusCreated)
}

// arch is the architecture of the nodes of the runtime.
func (w *world) arch() string {
	if w.cluster != nil {
		return w.cluster.arch
	}
	return environment.FakeArchitecture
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
			pgx.NamedArgs{"id": id, "name": name, "arch": w.arch()})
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

// track records a session of the test, so the cleanup deletes what it leaves in the cluster.
func (w *world) track(session string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sessions = append(w.sessions, session)
}

// trackNetwork records a network of the test: the Service of the cluster belongs to the network,
// not to a session.
func (w *world) trackNetwork(network string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.networks = append(w.networks, network)
}

// objects returns the names of the Pods and Secrets of the session in the kernel namespace, by
// the management label. The Service belongs to the network, not to the session.
func (w *world) objects(session string) []string {
	w.t.Helper()
	sel := metav1.ListOptions{LabelSelector: labelSession + "=" + session}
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

// waitUntilNone waits until the session has no object in the kernel namespace.
func (w *world) waitUntilNone(session string) {
	w.t.Helper()
	var left []string
	waitUntil(w.t, "the objects of the session to be deleted", k8sWait, func() bool {
		left = w.objects(session)
		return len(left) == 0
	})
}

// deleteObjects deletes what the test leaves of its sessions and networks in the cluster: the
// Pods, Secrets, Jobs, ResourceClaims and PodGroups by the management label of the session, and
// the Service of the network by its name. It runs when the worker has stopped.
func (w *world) deleteObjects() {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(w.t.Context()), cleanupWithin)
	defer cancel()
	w.mu.Lock()
	defer w.mu.Unlock()
	kube := w.cluster.kube
	background := metav1.DeletePropagationBackground
	for _, id := range w.sessions {
		sel := metav1.ListOptions{LabelSelector: labelSession + "=" + id}
		for what, err := range map[string]error{
			"pods":           kube.CoreV1().Pods(k8sNamespace).DeleteCollection(ctx, metav1.DeleteOptions{}, sel),
			"secrets":        w.deleteSecrets(ctx, sel),
			"jobs":           kube.BatchV1().Jobs(k8sNamespace).DeleteCollection(ctx, metav1.DeleteOptions{PropagationPolicy: &background}, sel),
			"resourceclaims": kube.ResourceV1().ResourceClaims(k8sNamespace).DeleteCollection(ctx, metav1.DeleteOptions{}, sel),
			"podgroups":      kube.SchedulingV1beta1().PodGroups(k8sNamespace).DeleteCollection(ctx, metav1.DeleteOptions{}, sel),
		} {
			w.logDelete(what+" of the session "+id, err)
		}
	}
	for _, id := range w.networks {
		err := kube.CoreV1().Services(k8sNamespace).Delete(ctx, "n-"+id, metav1.DeleteOptions{})
		w.logDelete("the Service of the network "+id, err)
	}
}

// deleteSecrets deletes the Secrets of the selector one by one: the ServiceAccount of the manager
// worker may delete a Secret but not a collection of them.
func (w *world) deleteSecrets(ctx context.Context, sel metav1.ListOptions) error {
	secrets := w.cluster.kube.CoreV1().Secrets(k8sNamespace)
	list, err := secrets.List(ctx, sel)
	if err != nil {
		return err
	}
	for _, o := range list.Items {
		if err := secrets.Delete(ctx, o.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// logDelete logs a failed delete; an object that is already gone is no failure.
func (w *world) logDelete(what string, err error) {
	if err != nil && !apierrors.IsNotFound(err) {
		w.t.Logf("cleanup: delete %s: %v", what, err)
	}
}
