# `scripts/`

An index of the top-level scripts, arranged by **when they run** rather than by what
they are about. Each row names its **caller**: a person, or the workflow / hook that
runs it automatically.

`.github/scripts/` holds the scripts that only GitHub Actions calls; they are listed
in the same tables. For the rules on keeping this index current, see `AGENTS.md` in
this directory.

## Installing the git hooks

Run one of these once per clone, from the repository root.

| Method | Command | Effect |
|---|---|---|
| Hooks path | `git config core.hooksPath scripts` | git runs the hooks in `scripts/` (`pre-commit` and `pre-push`) in place of the ones in `.git/hooks/` |
| Symlink | `ln -s "$PWD/scripts/pre-commit" "$(git rev-parse --git-path hooks)/pre-commit"`, and the same for `pre-push` | The other hooks in `.git/hooks/` keep running |

## Commit

| Script | What it does | Called by |
|---|---|---|
| `pre-commit` | The git hook: calls `pre-commit.sh` | auto: git, once installed |
| `pre-commit.sh` | Runs `go tool lint fmt` when a `.go` file is staged, `go run ./tools/changelog check` when a file in `changes/unreleased/` is staged, and `go run ./tools/doclint check --staged` on every commit that is not a merge. A change to the front matter of an English document alone is not one side of a pair when its `.ko.md` has no front matter and the body is unchanged | auto: `pre-commit` |

On a merge commit `pre-commit.sh` skips the document check: the pull request CI of each parent checks its documents.

## Push

| Script | What it does | Called by |
|---|---|---|
| `pre-push` | The git hook: calls `pre-push.sh` | auto: git, once installed |
| `pre-push.sh` | Runs no check, does not read stdin and exits 0. It stays because installed hooks call it | auto: `pre-push` |

## Schema change

| Script | What it does | Called by |
|---|---|---|
| `check-webui-relay.sh` | Compiles the WebUI queries (`--ref`, default `v2`) with the WebUI's `relay-compiler` against the schema `go run ./tools/apischema relay-schema` writes | a person, when a schema changes (`api/AGENTS.md`) |

## Local development

| Script | What it does | Called by |
|---|---|---|
| `k8s-local.sh` | `up` creates a local kind cluster (Kubernetes 1.37, Workload API and gang scheduling) and installs `deploy/k8s/` (kernel namespace, ServiceAccount, Role and ClusterRole of BEP-1099, a ReadWriteMany volume on a host directory, and a fake GPU: the example DRA driver of `deploy/k8s/local/dra-example-driver.yaml` with one device of 80Gi memory that allows multiple allocations, so a session of `cuda.mem` runs without a GPU), Envoy Gateway v1.10.1 with the GatewayClass `eg`, and the collection of kernel logs in the namespace `bai-logs`: VictoriaLogs (`deploy/k8s/local/victorialogs.yaml`, one instance, reached by the Collector alone) and an OpenTelemetry Collector on every node (`deploy/k8s/local/otel-collector.yaml`). With `BAI_K8S_METRICS=1` `up` also collects the CPU, memory, network and disk metrics of kernels (BEP-1097): VictoriaMetrics in the namespace `bai-metrics` (`deploy/k8s/local/victoriametrics.yaml`, reached by the Collector alone) and the metrics config of the Collector (`deploy/k8s/local/otel-collector-metrics.yaml`). A kernel also sends its own metrics over OTLP/HTTP to the Service `otel-collector-otlp` (`http://otel-collector-otlp.bai-logs.svc:4318`, the Collector of its node): the Pod is found by the address of the connection alone, the `backendai_*` the kernel wrote are replaced with the ids of that Pod, and a metric of a `backendai_` name or of a Pod Backend.AI did not make is dropped. The `current` of `net_rx` and `net_tx` is bytes a second and that of `io_read` and `io_write` is cumulative bytes (take the rate in the query for a value a second); the disk metrics count block device I/O alone. With `BAI_K8S_NODE_METRICS=1` as well (alone it fails before anything is made) `up` also collects the metrics of nodes: node-exporter on every node (`deploy/k8s/local/node-exporter.yaml`, reached by the Collector alone) and the config of the Collector for it (`deploy/k8s/local/otel-collector-node-metrics.yaml`). The stack has no network metrics of nodes: node-exporter uses no host network, so its network collectors are off. The cluster has two nodes: the control-plane node with the label `backend.ai/node-pool=kernel`, the node pool label of the runtime, and a worker node with the value `kernel-b` and its taint. `down` deletes the cluster, its kubeconfig and the volume directory it made (a directory with other files is kept). `env` prints the kube API address, the CA certificate and a ServiceAccount token. `proxy-up` builds and starts a Storage Proxy (BEP-1100, the api and the worker, as the current user) whose volume root is the host directory the PV of the volume points to, `proxy-down` stops it and deletes its files, `proxy-env` prints its address, id, tokens, worker key, the client listener address and file token key, and the volume directory, and `env` prints them after `proxy-up` | a person, to run the v2 Kubernetes runtime and its vfolders locally |
| `k8s-local-stack.sh` | The whole local v2 stack on the cluster of `k8s-local.sh`. `up` starts the cluster and the Storage Proxy (`k8s-local.sh up`, `proxy-up`), a PostgreSQL container of its own (`bai-local-db-<cluster>`, port 18432, not halfstack), runs `manager migrate up` and `manager seed apply`, makes the first superadmin, the domain, the policies, the resource groups `default` and `kernel-b`, the project, the user `admin@example.com`, the plain user `viewer@example.com` in no project, the `victorialogs` log data source, the execution environment of the cluster and its two clusters of nodes (the label value `kernel` for `default`, `kernel-b` for `kernel-b`), loads a kernel image (busybox; its command serves `<host name> <port>` with `httpd` on 8000 and 8001, so another `BAI_LOCAL_KERNEL_BASE` needs `sh`, `hostname` and busybox `httpd`), a Jupyter image (`python` slim by digest and `jupyterlab` by version, with the labels and the service definition of the app `jupyter`, which starts it with no token) and the entrypoint image (`build-entrypoint-image.sh`) into the cluster, sets the last one on the execution environment so that kernels run the kernel entrypoint (with no data gid where the nodes do not keep the group of the shared volume, as on macOS with OrbStack), forwards port 19428 of the host to VictoriaLogs, starts the Manager (port 18091) and the Manager worker as background processes (pid and log files in `<state dir>/stack`), and prints a token of the user (`manager token issue`; the token of the viewer is in the file `viewer.token` there). The Manager gets the client listener of the Storage Proxy and its file token key. `smoke` runs the vfolder and session flow with curl and that token (wrong token 401, vfolder ready, session with the vfolder running, a file written in the kernel on the storage, the kernel entrypoint not changeable by the user or root in the kernel, a file token that lists, makes a directory, renames, downloads a file, downloads a directory and files as a zip that `unzip` unpacks, and deletes on the Storage Proxy, terminate, delete and purge, directory removed, then a session of `cuda.mem` and one of `cuda.device` on the fake DRA GPU of `k8s-local.sh` (the driver `gpu.example.com`, which the execution environment names as its `gpu_driver` and `gpu_device_class`), a succeeding and a failing batch session (the Job, the exit code, one Pod, nothing left after the release grace of the worker, 1 minute), the session logs (`smoke-logs`), then the GPU and Pod settings of the execution environment (read, a setting changed and cleared, an invalid value rejected), the kernel Pod isolation (kind enforces NetworkPolicy with its default CNI: sessions without a network and sessions of another network or project cannot connect, the members of an isolated network and the same-project kernels of a `project` network can, a scope change follows, an invalid scope is a 400, the isolation off deletes the NetworkPolicies and on makes them again), and a session of three kernels and one of the kernel groups main 1 and sub 2 that name no network (the session-owned network and its headless Service, one PodGroup of 3, the main kernel reaching `sub1` and `sub2` by the short hostname, the network gone after the end), a deployment of two replicas on a runtime variant and a model folder (two replica sessions running in two Pods, the replica count changed to 1 leaves one session and one Pod, the termination leaves no session and no Pod), and the public addresses of sessions (a public ingress gateway group and a Gateway with a self-signed certificate reached through `kubectl port-forward` on port 18443; two preopen ports answer and are 503 while the session is stopped, the release of one address deletes its HTTPRoute alone, about a minute after the end the routes and the `sn-` Service are gone and the names are used again, and the same after a forced end with the worker killed and started again), and the apps of a session of the Jupyter image (`jupyter` and `ttyd` started through the API, which makes their ingress, and reached at their public addresses)) and exits non-zero on a failure. `smoke-logs` runs the session logs alone: ended batch sessions are read through REST and GraphQL after their Pods are deleted (time, stream, session and kernel compared); the plain user gets 403 and reads the session after it is shared and accepted; stdout and stderr, an empty line, Korean and special characters, a line of 40,000 characters and a line that holds `backendai_*` ids come out as written and the ids do not move it to another scope; 250 lines are read by pages of 17 in both orders; the lines of the bootstrap script and the first line of the command are in the default query; and the Pod of an ended kernel stays for the release grace while the next session takes its GPU. `smoke-address` runs the session addresses alone. `smoke-terminal` opens the websocket of ttyd (`go run ./tools/ttydidle`), sends no input for 5 minutes, then checks that an input gets its response; it takes about 6 minutes and is not part of `smoke`. Both resource groups are made with the network driver `kubernetes`. `smoke` also creates a session in each group and checks that its Pod runs on a node of the label value of the group. `token` issues another token, `env` prints the API address, the token and the token of the viewer (`BAI_LOCAL_VIEWER_TOKEN`), `status`, `logs manager|worker|logs-forward`. `down` stops the processes and removes the container, the kernel image, the Jupyter image, the entrypoint image, the Storage Proxy, the cluster and the state directory. With `BAI_K8S_METRICS=1` `up` also forwards port 18428 to VictoriaMetrics (`metrics-forward`) and registers it as the default metric data source, `smoke`, `status` and `down` know it from the state directory, and `smoke` runs `smoke-metrics`: CPU, memory, network (two sessions on one network) and disk of sessions through `scopedSessionMetric`, the project, resource group and agent scopes, no series of a Pod Backend.AI did not make, no connection from a kernel to VictoriaMetrics, and metrics a kernel sends over OTLP with the session id of another session stored with its own ids. With `BAI_K8S_NODE_METRICS=1` as well, `status` says so and `smoke-metrics` also checks `node_cpu_seconds_total` and `node_memory_MemAvailable_bytes` through `adminAgentMetric` (every registered agent) and `scopedAgentMetric` of each resource group (its agent alone), and no connection from a kernel to node-exporter; on a stack without it that part is skipped and says so | a person, to call the v2 REST API with a token on a local Kubernetes cluster |
| `build-entrypoint-image.sh` | `<image> amd64\|arm64` builds the entrypoint image of the Kubernetes runtime (`deploy/entrypoint/Dockerfile`): a `busybox` base with `cp`, the static kernel entrypoint of the checkout at `/entrypoint/entrypoint` and ttyd of the official release, fixed by version and SHA-256, at `/entrypoint/ttyd`. It pushes nothing | a person, and `k8s-local-stack.sh up` |
| `auth-local.sh` | The local verification environment of the v2 login methods (BEP-1101), the compose project `bai-auth-local` of `deploy/auth/local/` (not halfstack, ports on 127.0.0.1 only). `up` builds the webhook stub (`tools/webhookstub`), makes a self-signed LDAP certificate, starts Keycloak with the realms `bai-a` and `bai-b` (an OIDC client each, an OAuth2 client on `bai-a`, two users each; the realms support `form_post`; the relying party picks it with `response_mode`), OpenLDAP (StartTLS enforced, two users, `entryUUID`) and the webhook stub (a response chosen by the user name: authenticated, rejected, unavailable, slow, input required, invalid credentials) and waits until each answers. `down` removes the containers, volumes and the files `up` made in the state directory. `logs <service>` and `exec <service> <cmd>` run in its containers, and `env` prints the values to register the instances (issuer, client id and secret, OAuth2 endpoints, LDAP address, bind DN, CA file, webhook address and secret) as quoted assignments. The webhook request, response and `X-Signature: sha256=` format are a temporary contract of the stub; the Manager webhook kind defines the real one. The test users and the recheck steps are in the header of the script | a person, to try the v2 login methods locally |

### Run sessions and vfolders on local Kubernetes with a token

Needs docker (or OrbStack), kind, kubectl, go, curl, jq, openssl, psql and uuidgen.

```sh
scripts/k8s-local-stack.sh up       # cluster, Storage Proxy, PostgreSQL, Manager, worker; prints the token
scripts/k8s-local-stack.sh smoke    # the vfolder, session, fake GPU, batch, multi-kernel, deployment, session address and app flows, exit code 0 on success
scripts/k8s-local-stack.sh smoke-logs   # the logs of ended sessions (about 2 minutes, part of smoke)
scripts/k8s-local-stack.sh smoke-metrics    # the metrics of sessions, on a stack of `BAI_K8S_METRICS=1 ... up` (part of its smoke)
scripts/k8s-local-stack.sh smoke-terminal   # a terminal with no input for 5 minutes (about 6 minutes)
scripts/k8s-local-stack.sh down     # removes everything `up` made
```

`up` takes about a minute. The calls go to `http://127.0.0.1:18091/api/v2` with `Authorization: Bearer <token>`; `scripts/k8s-local-stack.sh env` prints the address, the token and the token of the viewer (a plain user). Ports: `BAI_LOCAL_MANAGER_PORT`, `BAI_LOCAL_DB_PORT`, `BAI_STORAGE_PROXY_PORT`, `BAI_STORAGE_PROXY_CLIENT_PORT`, `BAI_LOCAL_GATEWAY_PORT` (of the session address smoke), `BAI_LOCAL_LOGS_PORT` (of VictoriaLogs), `BAI_LOCAL_METRICS_PORT` (of VictoriaMetrics, with metrics); the options of `k8s-local.sh` (`BAI_K8S_CLUSTER`, `BAI_K8S_METRICS` and so on) apply. `up` stops before it makes anything when the cluster or the container exists or a port is in use, and `down` removes only a stack that `up` marked. To run two stacks, give each its own `BAI_K8S_CLUSTER` and the six ports (`BAI_LOCAL_GATEWAY_PORT` defaults to 18443), seven with metrics (`BAI_LOCAL_METRICS_PORT` defaults to 18428). By hand:

```sh
eval "$(scripts/k8s-local-stack.sh env)"
curl -H "Authorization: Bearer $BAI_LOCAL_TOKEN" "$BAI_LOCAL_API/vfolders"
```

The user is a superadmin: a plain user cannot create a session (`image_create_forbidden`), because the image row, made by SQL, has no node in the permission graph. `smoke` checks the API calls of that user, not the permission paths of plain users. The first superadmin comes from SQL, because no command makes one. The worker runs with `-poll-interval 1s`, `-acquire-delay 50ms`, `-environments-sync-interval 2s` and `-environments-node-interval 2s`; with the defaults a vfolder takes a minute to become ready. `smoke` can run again and again: it names what it makes with a suffix and ends what a failed run leaves.

## Pull-request CI

| Script | What it does | Called by |
|---|---|---|
| `.github/scripts/check-removed-files.sh` | Fails when a file matching one of the given name patterns is in the repository | auto: `ci.yml` |
| `.github/scripts/check-build-tag.sh` | Fails when a Go file of the given packages is in the default build, that is, lacks the build tag | auto: `ci.yml` |
| `.github/scripts/cancel-superseded-runs.sh` | Cancels the workflow runs that a newer push to the same branch superseded | auto: `cancel-superseded.yml` |
| `.github/scripts/delete-ref-caches.sh` | Deletes every cache entry under a ref, such as a closed pull request's | auto: `cleanup-pr-caches.yml` |
| `.github/scripts/age-go-cache.sh` | Sets the modification time of the files of a Go build cache or a golangci-lint cache two hours back, so `go run ./tools/gocache prune` can tell the entries a run did not use | auto: the `lint` job of `ci.yml` (golangci-lint cache); `actions/go-setup`, used by `ci.yml`, `test.yml`, `vuln.yml`, `release.yml`, `nvd-cve-watch.yml` |

## Release

| Script | What it does | Called by |
|---|---|---|
| `.github/scripts/build-release.sh` | Builds every `main` package under `cmd/` for linux amd64 and arm64 | auto: `release.yml` |
