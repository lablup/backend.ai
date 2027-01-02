#!/usr/bin/env bash
# Starts and stops the whole local v2 stack on the kind cluster of k8s-local.sh: the cluster and the
# Storage Proxy (k8s-local.sh up, proxy-up), a PostgreSQL container of its own, the v2 Manager and
# the Manager worker as background processes, a port-forward to the VictoriaLogs of the kernel logs,
# a user token, and two public Gateways and an authenticated one with their ingress gateway groups,
# each on a port of 127.0.0.1 that kind maps to a node port of its Service. The Gateway of the
# authenticated group asks a second Manager, which runs in the cluster on the same database, about
# every request (ext_authz). With
# BAI_K8S_METRICS=1, also the collection of the CPU, memory, network and disk
# metrics of kernels and a port-forward to its VictoriaMetrics; `smoke`, `status` and `down` then know it from
# the state directory. With BAI_K8S_NODE_METRICS=1 as well, also the
# collection of the metrics of nodes, known the same way. Sessions and vfolders are then
# called with curl and the token on the REST API of the Manager (<api>/api/v2). The main CLI
# (./bai) is not used.
#
# Subcommands:
#   up           bring everything up and print the API address and the token of the user
#   down         stop the processes, remove the container and its volume, the kernel image, the
#                Jupyter image, the entrypoint image, the Manager image, the Storage Proxy and the
#                cluster, and delete the state directory
#   status       print what runs
#   env          print the API address, the user token, the token of the viewer (a plain user) and
#                the CA, domains and ports of the addresses as shell variables; a certificate of the
#                Gateways that is expired or expires within a day is made again
#                first. It fails and prints no value when any port of the addresses does not answer
#   token        issue another token to the user and print it
#   smoke        run the vfolder and session flow, a session of each resource group on its node, the
#                cuda.mem and cuda.device sessions on the fake GPU, the batch sessions, the multi-kernel
#                sessions, a deployment of two
#                replicas (scaled to one and terminated), the public addresses of sessions and the
#                apps Jupyter and ttyd started through the API, the session logs (smoke-logs) and, on a
#                stack with metrics, the session metrics (smoke-metrics), with curl and the token; exit
#                non-zero on a failure
#   smoke-address  run the public addresses of sessions alone
#   smoke-logs   run the session logs alone: the lines of ended batch sessions read through REST and
#                GraphQL after their Pods are deleted, the refusal of a plain user and the share of a
#                session to it, the text of the lines, the paging and the release of the GPU during the
#                grace time
#   smoke-metrics  run the session metrics alone (a stack with metrics): CPU, memory, network and
#                disk of sessions through GraphQL, the project, resource group and agent scopes, no
#                series of a Pod Backend.AI did not make, no connection from a kernel to VictoriaMetrics, and
#                metrics sent over OTLP from a kernel stored with the ids of its Pod;
#                on a stack with node metrics, also the CPU and memory of every node through GraphQL,
#                the resource group scopes and no connection from a kernel to node-exporter
#   smoke-terminal  keep a terminal of ttyd open for 5 minutes with no input, then check that an
#                input gets its response; takes about 6 minutes and is not part of smoke
#   logs <name>  print a log: manager, manager-api (the Manager Pod), worker, logs-forward,
#                metrics-forward
#
# `up` does, in order. Before it makes anything it checks that the cluster and the container do not
# exist and that the ports are free; `down` removes only a stack that `up` marked.
#   1. k8s-local.sh up (with the port mappings of the three Gateways) and proxy-up, and the service
#      account token of the cluster
#   2. the kernel image (busybox; its command runs `httpd` on the ports 8000 and 8001, then
#      `sleep infinity`), the Jupyter image (python slim,
#      jupyterlab and notebook, with the labels and the service definition of the app `jupyter`) and
#      the entrypoint image
#      (build-entrypoint-image.sh) loaded into the cluster. A kernel Pod runs the kernel
#      entrypoint of the last one (BEP-1090)
#   3. the PostgreSQL container, `manager migrate up` and `manager seed apply` (the role presets)
#   4. the domain, policies and user `setup` (SQL: no command makes the first superadmin)
#   5. the worker key of the Storage Proxy (`worker storage-proxy-key put`)
#   6. `kubectl port-forward` to VictoriaLogs (`logs-forward`) and, with metrics, to VictoriaMetrics
#      (`metrics-forward`), then the Manager, with the Storage
#      Proxy and its file token key, and its token for `setup`
#   7. through the API as `setup`: the domain default, the policies named local (a migration makes
#      the ones named default, and the slot types cpu and mem), the
#      credential and the execution environment of the cluster, the resource groups default and
#      kernel-b (the nodes of one node label value each), the project, the user admin@example.com (a
#      superadmin), the user viewer@example.com (a plain user in no project), the log data source of
#      VictoriaLogs, with metrics the default metric data source of VictoriaMetrics, the container
#      registry and its global namespace; by SQL
#      the storage volume and the image rows of the kernel and the Jupyter image (no API registers
#      them)
#   8. the worker, with the Service of the Manager Pod in its gateway auth file, and `manager token
#      issue` for admin@example.com and viewer@example.com
#   9. the Manager Pod: an image of a static `manager` for the architecture of the nodes, loaded into
#      the cluster, the database container connected to the docker network of kind, and in the kernel
#      namespace the Secret of the database URL, a Deployment and the Service bai-manager-api on the
#      port 8081. The Gateways alone call it; the Manager of the host serves the API
#  10. a self-signed certificate of *.a.pub.bai-local.test, *.b.pub.bai-local.test and
#      *.auth.bai-local.test (30 days, the Secret local-public-tls), and for each of local-public-a,
#      local-public-b and local-authenticated: an EnvoyProxy that gives the Service of the Gateway
#      the type NodePort and a fixed node port, the Gateway, the wait until its port of the host
#      answers 404 over TLS and, through the
#      API, an ingress gateway group of its purpose and domain that the domain and the project may
#      use; then the wait until the Gateway of local-authenticated has its ext_authz settings applied.
#      The smoke of the addresses uses local-public-a. No group becomes a default one
# A plain user cannot create a session: the image row made by SQL has no node in the permission
# graph (the session answers image_create_forbidden), so the user is a superadmin. `smoke` checks the
# API calls of that user; the permission paths of plain users it checks are those of session logs.
#
# The kernel entrypoint checks the group of each vfolder. A file share between the host and the
# nodes that does not keep the group (macOS: OrbStack shows each file as owned by the process that
# reads it) makes every check fail, so the execution environment gets no data gid there, and the
# entrypoint checks the mode of a vfolder alone.
#
# Requires docker (or OrbStack), kind, kubectl, go, curl, jq, openssl, psql and uuidgen. Two stacks
# at once need their own BAI_K8S_CLUSTER, BAI_LOCAL_MANAGER_PORT, BAI_LOCAL_DB_PORT,
# BAI_STORAGE_PROXY_PORT, BAI_STORAGE_PROXY_CLIENT_PORT, BAI_LOCAL_GATEWAY_PORT,
# BAI_LOCAL_GATEWAY_B_PORT, BAI_LOCAL_GATEWAY_AUTH_PORT, BAI_LOCAL_LOGS_PORT and, with metrics,
# BAI_LOCAL_METRICS_PORT. Run from any
# directory; the files are in <state dir>/stack, <state dir> being the one of k8s-local.sh
# (${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/<cluster name>). The script does not touch
# halfstack or ~/.kube/config. Never commit the files of the state directory: they hold tokens.
#
# Environment variables (those of k8s-local.sh also apply):
#   BAI_LOCAL_DB_PORT        port of the PostgreSQL container on 127.0.0.1 (default 18432)
#   BAI_LOCAL_MANAGER_PORT   port of the Manager api on 127.0.0.1 (default 18091)
#   BAI_LOCAL_GATEWAY_PORT   port on 127.0.0.1 mapped to the Gateway local-public-a
#                            (default 18443)
#   BAI_LOCAL_GATEWAY_B_PORT  port on 127.0.0.1 mapped to the Gateway local-public-b
#                            (default 18444)
#   BAI_LOCAL_GATEWAY_AUTH_PORT
#                            port on 127.0.0.1 mapped to the Gateway local-authenticated
#                            (default 18445)
#   BAI_LOCAL_LOGS_PORT      port on 127.0.0.1 forwarded to VictoriaLogs (default 19428)
#   BAI_LOCAL_METRICS_PORT   port on 127.0.0.1 forwarded to VictoriaMetrics (default 18428)
#   BAI_LOCAL_DB_IMAGE       image of the PostgreSQL container (default postgres:16.3-alpine)
#   BAI_LOCAL_KERNEL_BASE    base image of the kernel image the script builds and loads into the
#                            cluster; the command of the image runs `httpd` and `sleep infinity`,
#                            so the base needs `sh`, `hostname` and busybox `httpd`
#                            (default busybox:1.37)
#   BAI_LOCAL_WORKER_POLL_INTERVAL
#                            poll interval of the worker (default 1s; the worker itself: 1m)
set -euo pipefail

# The binaries read BACKEND_AI_* variables of the shell: drop them, so nothing of a shell that
# points at another database (halfstack) reaches the stack.
# shellcheck disable=SC2046
unset $(compgen -e | grep '^BACKEND_AI_' || true)

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd "$script_dir/.." && pwd)
k8s_local=$script_dir/k8s-local.sh

cluster=${BAI_K8S_CLUSTER:-bai-local}
cache_root=${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s
state_dir=$cache_root/$cluster
kubeconfig=$state_dir/kubeconfig
stack_dir=$state_dir/stack
db_port=${BAI_LOCAL_DB_PORT:-18432}
manager_port=${BAI_LOCAL_MANAGER_PORT:-18091}
gateway_port=${BAI_LOCAL_GATEWAY_PORT:-18443}
gateway_b_port=${BAI_LOCAL_GATEWAY_B_PORT:-18444}
gateway_auth_port=${BAI_LOCAL_GATEWAY_AUTH_PORT:-18445}
# The node ports of the Services of the Gateways, which kind maps the ports above to.
gateway_node_port=30443
gateway_b_node_port=30444
gateway_auth_node_port=30445
logs_port=${BAI_LOCAL_LOGS_PORT:-19428}
metrics_port=${BAI_LOCAL_METRICS_PORT:-18428}
metrics=${BAI_K8S_METRICS:-}
node_metrics=${BAI_K8S_NODE_METRICS:-}
db_image=${BAI_LOCAL_DB_IMAGE:-postgres:16.3-alpine}
kernel_base=${BAI_LOCAL_KERNEL_BASE:-busybox:1.37}

db_name=bai-local-db-$cluster
kernel_image=bai-local-kernel-$cluster:1
entrypoint_image=bai-local-entrypoint-$cluster:1
jupyter_image=bai-local-jupyter-$cluster:1
manager_image=bai-local-manager-$cluster:1
# The Deployment and the Service of the Manager in the cluster, and its port.
manager_api=bai-manager-api
manager_api_port=8081
# The docker network of the nodes of kind.
kind_network=${KIND_EXPERIMENTAL_DOCKER_NETWORK:-kind}
# python:3.13-slim, the index of its architectures.
jupyter_base=python@sha256:8ecf205d1da0963036b80808e1d91b2a92c6eb305ecf9e663b5b4934e33d0f1f
jupyterlab_version=4.7.0
# Serves /tree of the server of jupyterlab.
notebook_version=7.7.0
# The port of the app `jupyter` of the Jupyter image.
jupyter_port=8888
namespace=bai-kernel
# The driver and the DeviceClass of the fake GPU of k8s-local.sh. The execution environment names
# them; it is not the default GPU driver of the runtime.
gpu_driver=gpu.example.com
mount_path=/home/work/data
# Where the kernel Pod mounts the entrypoint image (the default EntrypointDir of the runtime).
entrypoint_dir=/opt/backend.ai/entrypoint
# The ports the kernel image serves "<host name> <port>" on, for the addresses of a session.
app_ports=(8000 8001)
# The host name of the Pod of the main kernel of a session.
main_hostname=main1
# The domains of the public ingress gateway groups are under this one; a client connects to the
# port of the host of the group instead of resolving them (curl --connect-to).
wildcard_base=pub.bai-local.test
gateway_domain_a=a.$wildcard_base
gateway_domain_b=b.$wildcard_base
# The domain of the authenticated ingress gateway group.
gateway_domain_auth=auth.bai-local.test
# The Secret of the certificate of the Gateways.
gateway_secret=local-public-tls
# The resources of a session of the Jupyter image: the server does not start in the 30 seconds of an
# app start with those of the other sessions.
jupyter_cpu=1
jupyter_mem=536870912
setup_email=setup@example.com
user_email=admin@example.com
viewer_email=viewer@example.com
api=http://127.0.0.1:$manager_port/api/v2
gql_api=http://127.0.0.1:$manager_port/api/admin/gql
# The database user is the superuser of the container. Its port is published on 127.0.0.1 only; the
# Manager Pod reaches it on the docker network of kind.
db_password=bai-local
db_url="postgres://postgres:$db_password@127.0.0.1:$db_port/backend?sslmode=disable"

bin_dir=$stack_dir/bin
proxy_port=${BAI_STORAGE_PROXY_PORT:-6022}
proxy_client_port=${BAI_STORAGE_PROXY_CLIENT_PORT:-6021}
export BACKEND_AI_POSTGRES_URL=$db_url
# migrate up connects to the listen URL when it is set.
export BACKEND_AI_POSTGRES_LISTEN_URL=$db_url

usage() {
	echo "usage: $0 up|down|status|env|token|smoke|smoke-address|smoke-logs|smoke-metrics|smoke-terminal|logs <manager|manager-api|worker|logs-forward|metrics-forward>" >&2
	exit 2
}

die() {
	echo "$*" >&2
	exit 1
}

require() {
	command -v "$1" >/dev/null 2>&1 || die "$1 is required"
}

kc() {
	kubectl --kubeconfig "$kubeconfig" "$@"
}

sql() {
	psql "$db_url" -X -q -v ON_ERROR_STOP=1 -At "$@"
}

validate() {
	[[ $db_port =~ ^[0-9]+$ ]] || die "BAI_LOCAL_DB_PORT must be a number: $db_port"
	[[ $manager_port =~ ^[0-9]+$ ]] || die "BAI_LOCAL_MANAGER_PORT must be a number: $manager_port"
	[[ $gateway_port =~ ^[0-9]+$ ]] || die "BAI_LOCAL_GATEWAY_PORT must be a number: $gateway_port"
	[[ $gateway_b_port =~ ^[0-9]+$ ]] || die "BAI_LOCAL_GATEWAY_B_PORT must be a number: $gateway_b_port"
	[[ $gateway_auth_port =~ ^[0-9]+$ ]] || die "BAI_LOCAL_GATEWAY_AUTH_PORT must be a number: $gateway_auth_port"
	[ "$gateway_port" != "$gateway_b_port" ] || die "BAI_LOCAL_GATEWAY_PORT and BAI_LOCAL_GATEWAY_B_PORT must differ: $gateway_port"
	[ "$gateway_port" != "$gateway_auth_port" ] || die "BAI_LOCAL_GATEWAY_PORT and BAI_LOCAL_GATEWAY_AUTH_PORT must differ: $gateway_port"
	[ "$gateway_b_port" != "$gateway_auth_port" ] || die "BAI_LOCAL_GATEWAY_B_PORT and BAI_LOCAL_GATEWAY_AUTH_PORT must differ: $gateway_b_port"
	[[ $logs_port =~ ^[0-9]+$ ]] || die "BAI_LOCAL_LOGS_PORT must be a number: $logs_port"
	[[ $metrics_port =~ ^[0-9]+$ ]] || die "BAI_LOCAL_METRICS_PORT must be a number: $metrics_port"
	[[ -z $metrics || $metrics = 1 ]] || die "BAI_K8S_METRICS must be 1 or unset: $metrics"
	[[ -z $node_metrics || $node_metrics = 1 ]] || die "BAI_K8S_NODE_METRICS must be 1 or unset: $node_metrics"
	[[ $cluster =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || die "BAI_K8S_CLUSTER must be a DNS label: $cluster"
}

# metrics_on succeeds when `up` made the stack with metrics.
metrics_on() {
	[ -e "$stack_dir/metrics" ]
}

# node_metrics_on succeeds when `up` made the stack with the metrics of nodes.
node_metrics_on() {
	[ -e "$stack_dir/node-metrics" ]
}

# pid_running returns 0 when the pid file names a live process of this stack (its binary, or the
# port-forward of its cluster), so a recycled pid is never signalled.
pid_running() {
	local pid mark=$bin_dir/$1
	case $1 in
	logs-forward) mark="--kubeconfig $kubeconfig port-forward -n bai-logs" ;;
	metrics-forward) mark="--kubeconfig $kubeconfig port-forward -n bai-metrics" ;;
	# Made by an earlier version of this script; `down` stops them.
	gateway-*-forward) mark="--kubeconfig $kubeconfig port-forward -n envoy-gateway-system" ;;
	esac
	[ -f "$stack_dir/$1.pid" ] || return 1
	pid=$(cat "$stack_dir/$1.pid")
	[[ $pid =~ ^[0-9]+$ ]] || return 1
	ps -p "$pid" -o command= 2>/dev/null | grep -qF -- "$mark"
}

stop_one() {
	local pid
	pid_running "$1" || return 0
	pid=$(cat "$stack_dir/$1.pid")
	kill "$pid" || true
	for _ in $(seq 1 150); do
		kill -0 "$pid" 2>/dev/null || return 0
		sleep 0.1
	done
	die "the process $pid of the $1 did not stop"
}

db_exists() {
	docker ps -a --format '{{.Names}}' | grep -qx "$db_name"
}

db_running() {
	docker ps --format '{{.Names}}' | grep -qx "$db_name"
}

port_in_use() {
	(exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
}

cluster_exists() {
	kind get clusters 2>/dev/null | grep -qx "$cluster"
}

# preflight stops before `up` makes anything when something of this stack, or of another work, is
# there already: `down` deletes what the marker names, so it must not be made over another's.
preflight() {
	local port
	[ ! -e "$stack_dir/up" ] || die "the stack is up; run $0 down first"
	! cluster_exists || die "the cluster $cluster exists"
	! db_exists || die "the container $db_name exists"
	for port in "$manager_port" "$db_port" "$proxy_port" "$proxy_client_port" "$logs_port" "$gateway_port" "$gateway_b_port" "$gateway_auth_port"; do
		! port_in_use "$port" || die "the port $port is in use; set BAI_LOCAL_MANAGER_PORT, BAI_LOCAL_DB_PORT, BAI_STORAGE_PROXY_PORT, BAI_STORAGE_PROXY_CLIENT_PORT, BAI_LOCAL_LOGS_PORT, BAI_LOCAL_GATEWAY_PORT, BAI_LOCAL_GATEWAY_B_PORT or BAI_LOCAL_GATEWAY_AUTH_PORT"
	done
	[ -z "$metrics" ] || ! port_in_use "$metrics_port" || die "the port $metrics_port is in use; set BAI_LOCAL_METRICS_PORT"
}

# start_process starts a command in the background with the log and pid file of the name. Job
# control gives it a process group of its own, so a Ctrl-C of the script does not stop it.
start_process() {
	local name=$1
	shift
	set -m
	nohup "$@" </dev/null >"$stack_dir/$name.log" 2>&1 &
	echo $! >"$stack_dir/$name.pid"
	set +m
}

# start_one starts the binary of the name with start_process.
start_one() {
	local name=$1
	shift
	start_process "$name" "$bin_dir/$name" "$@"
}

# start_logs_forward forwards logs_port of the host to VictoriaLogs and waits until it answers.
start_logs_forward() {
	start_process logs-forward kubectl --kubeconfig "$kubeconfig" port-forward -n bai-logs \
		--address 127.0.0.1 service/victorialogs "$logs_port:9428"
	wait_started logs-forward curl -fs "http://127.0.0.1:$logs_port/health"
}

# start_metrics_forward forwards metrics_port of the host to VictoriaMetrics and waits until it
# answers.
start_metrics_forward() {
	start_process metrics-forward kubectl --kubeconfig "$kubeconfig" port-forward -n bai-metrics \
		--address 127.0.0.1 service/victoriametrics "$metrics_port:8428"
	wait_started metrics-forward curl -fs "http://127.0.0.1:$metrics_port/health"
}

wait_for() {
	local what=$1 tries=$2
	shift 2
	for _ in $(seq 1 "$tries"); do
		if "$@" >/dev/null 2>&1; then
			return 0
		fi
		sleep 0.5
	done
	die "timed out waiting for $what"
}

# wait_started waits until the command succeeds while the process of the stack named runs. A
# process that ended is a failure: its log is printed.
wait_started() {
	local name=$1
	shift
	for _ in $(seq 1 120); do
		if ! pid_running "$name"; then
			tail -n 20 "$stack_dir/$name.log" >&2 || true
			die "the $name stopped; run $0 down"
		fi
		if "$@" >/dev/null 2>&1; then
			return 0
		fi
		sleep 0.5
	done
	die "timed out waiting for the $name"
}

start_db() {
	docker run -d --name "$db_name" -p "127.0.0.1:$db_port:5432" \
		-e POSTGRES_PASSWORD="$db_password" -e POSTGRES_DB=backend "$db_image" >/dev/null
	wait_for "the database" 120 sql -c 'SELECT 1'
	# The first start of the image restarts the server once: wait for the second answer.
	sleep 1
	wait_for "the database" 120 sql -c 'SELECT 1'
}

build_binaries() {
	mkdir -p "$bin_dir"
	go -C "$repo_root" build -o "$bin_dir/manager" ./cmd/manager
	go -C "$repo_root" build -o "$bin_dir/worker" ./cmd/worker
}

# build_kernel_image builds the kernel image and loads it into the cluster. Its command serves
# "<host name> <port>" on each of the app_ports, as a server of a user on a preopen port does, and
# keeps running. The kernel entrypoint runs it for a replica without a startup command and for a
# session that chooses it.
build_kernel_image() {
	docker build -q -t "$kernel_image" --build-arg "BASE=$kernel_base" --build-arg "APP_PORTS=${app_ports[*]}" - >/dev/null <<'EOF'
ARG BASE
FROM ${BASE}
ARG APP_PORTS
ENV APP_PORTS=${APP_PORTS}
CMD ["sh", "-c", "mkdir -p /tmp/www; for port in $APP_PORTS; do mkdir -p /tmp/www/$port; echo \"$(hostname) $port\" >/tmp/www/$port/index.html; httpd -p $port -h /tmp/www/$port; done; exec sleep infinity"]
EOF
	kind load docker-image "$kernel_image" --name "$cluster" >/dev/null
}

# build_jupyter_image builds the Jupyter image and loads it into the cluster. Its labels declare the
# app `jupyter`, and its service definition starts JupyterLab on the port with no token and no
# password: the address of the smoke is public. The server serves /lab and, with notebook, /tree.
build_jupyter_image() {
	docker build -q -t "$jupyter_image" --build-arg "BASE=$jupyter_base" --build-arg "VERSION=$jupyterlab_version" \
		--build-arg "NOTEBOOK_VERSION=$notebook_version" --build-arg "PORT=$jupyter_port" - >/dev/null <<'EOF'
ARG BASE
FROM ${BASE}
ARG VERSION
ARG NOTEBOOK_VERSION
ARG PORT
RUN pip install --no-cache-dir "jupyterlab==${VERSION}" "notebook==${NOTEBOOK_VERSION}"
LABEL ai.backend.service-ports="jupyter:http:${PORT}" ai.backend.runtime-path="/usr/local/bin/python"
COPY <<'JSON' /etc/backend.ai/service-defs/jupyter.json
{
  "prestart": [
    {
      "action": "write_tempfile",
      "args": {
        "body": [
          "c.ServerApp.ip = '0.0.0.0'\n",
          "c.ServerApp.port = {ports[0]}\n",
          "c.IdentityProvider.token = ''\n"
        ]
      },
      "ref": "jupyter_cfg"
    }
  ],
  "command": ["{runtime_path}", "-m", "jupyterlab", "--no-browser", "--config", "{jupyter_cfg}"]
}
JSON
CMD ["sleep", "infinity"]
EOF
	kind load docker-image "$jupyter_image" --name "$cluster" >/dev/null
}

# build_entrypoint_image builds the entrypoint image for the architecture of the nodes and loads it
# into the cluster.
build_entrypoint_image() {
	local arch
	arch=$(kc get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}')
	"$script_dir/build-entrypoint-image.sh" "$entrypoint_image" "$arch" >/dev/null
	kind load docker-image "$entrypoint_image" --name "$cluster" >/dev/null
}

# build_manager_image builds the image of a static `manager` for the architecture of the nodes and
# loads it into the cluster.
build_manager_image() {
	local arch context=$stack_dir/manager-image
	arch=$(kc get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}')
	mkdir -p "$context"
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go -C "$repo_root" build -trimpath -o "$context/manager" ./cmd/manager
	docker build -q --platform "linux/$arch" --provenance=false -t "$manager_image" -f - "$context" >/dev/null <<'EOF'
FROM scratch
COPY --chmod=0755 manager /manager
USER 65532:65532
ENTRYPOINT ["/manager"]
EOF
	kind load docker-image "$manager_image" --name "$cluster" >/dev/null
}

# start_manager_api runs the Manager of the ext_authz checks in the kernel namespace and waits until
# it listens. It reaches the database container at its address on the docker network of kind.
start_manager_api() {
	local db_address
	build_manager_image
	# The sessions' kernels can also reach the database over this network with its known password.
	# That is accepted: the stack is local only and holds throwaway data.
	docker network connect "$kind_network" "$db_name"
	db_address=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$kind_network\").IPAddress}}" "$db_name")
	[ -n "$db_address" ] || die "the container $db_name has no address on the network $kind_network"
	kc create secret generic "$manager_api" -n "$namespace" \
		--from-literal="postgres-url=postgres://postgres:$db_password@$db_address:5432/backend?sslmode=disable" \
		--dry-run=client -o yaml | kc apply -f - >/dev/null
	kc apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: $manager_api, namespace: $namespace}
spec:
  replicas: 1
  selector: {matchLabels: {app: $manager_api}}
  template:
    metadata: {labels: {app: $manager_api}}
    spec:
      automountServiceAccountToken: false
      containers:
        - name: manager
          image: $manager_image
          env:
            - {name: BACKEND_AI_MANAGER_LISTEN_ADDR, value: "0.0.0.0:$manager_api_port"}
            - {name: BACKEND_AI_POSTGRES_URL, valueFrom: {secretKeyRef: {name: $manager_api, key: postgres-url}}}
          ports: [{containerPort: $manager_api_port}]
          readinessProbe: {tcpSocket: {port: $manager_api_port}}
---
apiVersion: v1
kind: Service
metadata: {name: $manager_api, namespace: $namespace}
spec:
  selector: {app: $manager_api}
  ports: [{port: $manager_api_port, targetPort: $manager_api_port}]
EOF
	if ! kc rollout status "deployment/$manager_api" -n "$namespace" --timeout=120s >/dev/null; then
		kc logs "deployment/$manager_api" -n "$namespace" --tail=20 >&2 || true
		die "the $manager_api did not start; run $0 down"
	fi
}

# bootstrap makes the rows the first superadmin needs: a domain, the policies and the user, all of
# the name system. The rows have no node in the permission graph, so the superadmin only sets up:
# the domain, the policies and the user of the stack are made through the API.
bootstrap() {
	sql <<EOF
INSERT INTO domains (name, state) VALUES ('system', 'ready');
INSERT INTO resource_policies (name, default_for_unspecified) VALUES ('system', 'UNLIMITED');
INSERT INTO storage_policies (name, permissions) VALUES ('system', ARRAY[]::varchar[]);
INSERT INTO users (username, email, domain_id, role, sudo_session_enabled, resource_policy_id, storage_policy_id, email_verified)
SELECT 'setup', '$setup_email', d.id, 'superadmin', false, r.id, s.id, true
FROM domains d, resource_policies r, storage_policies s
WHERE d.name = 'system' AND r.name = 'system' AND s.name = 'system';
EOF
}

# issue_token prints a token of the user; the name is made unique.
issue_token() {
	local out
	if ! out=$("$bin_dir/manager" token issue --user "$1" --name "$2-$(date +%s)-$RANDOM" --expires 30d 2>>"$stack_dir/token.log"); then
		tail -n 5 "$stack_dir/token.log" >&2
		die "issue a token to $1"
	fi
	printf '%s\n' "$out"
}

# curl_api sends a request and keeps the body in $stack_dir/last.json; it prints the status.
# usage: curl_api <token> <method> <path> [json body]
curl_api() {
	local token=$1 method=$2 path=$3 body=${4:-}
	local args=(-sS --connect-timeout 5 --max-time 30 -o "$stack_dir/last.json" -w '%{http_code}' -X "$method" -H "Authorization: Bearer $token")
	if [ -n "$body" ]; then
		args+=(-H 'Content-Type: application/json' --data "$body")
	fi
	curl "${args[@]}" "$api$path"
}

# call_api is curl_api that fails unless the status is the wanted one, and prints the body.
call_api() {
	local token=$1 method=$2 path=$3 want=$4 body=${5:-} got
	got=$(curl_api "$token" "$method" "$path" "$body")
	if [ "$got" != "$want" ]; then
		echo "$method $path: $got, want $want: $(cat "$stack_dir/last.json")" >&2
		return 1
	fi
	cat "$stack_dir/last.json"
}

id_of() {
	jq -er .id
}

# shared_data_gid prints the data gid of the execution environment: the group of the vfolders, or
# null when a node does not see the group the host gives a directory of the shared volume.
shared_data_gid() {
	local probe node
	probe=$(mktemp -d "$BAI_STORAGE_VOLUME_DIR/.gid-probe.XXXXXX") || die "cannot make a directory in $BAI_STORAGE_VOLUME_DIR"
	if ! chgrp "$BAI_STORAGE_DATA_GID" "$probe"; then
		rmdir "$probe"
		die "cannot give a directory of the shared volume the group $BAI_STORAGE_DATA_GID"
	fi
	if ! node=$(docker exec "$cluster-control-plane" stat -c %g "/var/bai/volumes/$BAI_STORAGE_VOLUME_ID/${probe##*/}"); then
		rmdir "$probe"
		die "cannot read the group of the shared volume on the node $cluster-control-plane"
	fi
	rmdir "$probe" || die "cannot remove $probe"
	if [ "$node" = "$BAI_STORAGE_DATA_GID" ]; then
		echo "$BAI_STORAGE_DATA_GID"
	else
		echo "the nodes do not see the group of the shared volume ($node, the host gave $BAI_STORAGE_DATA_GID): no data gid" >&2
		echo null
	fi
}

# register_image makes the row of a docker image of the cluster and prints its id. The labels and the
# CMD of the image are saved, so that a session gets the apps of the labels and a kernel runs the
# command when the create asks for it (runs_image_command). No ENTRYPOINT is saved: the images have
# none. Args: image, namespace id, architecture.
register_image() {
	local image=$1 namespace_id=$2 arch=$3 labels cmd
	labels=$(docker image inspect --format '{{json .Config.Labels}}' "$image")
	cmd=$(docker image inspect --format '{{json .Config.Cmd}}' "$image")
	sql -v labels="$labels" -v cmd="$cmd" <<EOF
INSERT INTO images (name, image, tag, registry, namespace_id, architecture, config_digest, size_bytes, type, labels, entrypoint, cmd)
VALUES ('$image', '$image', 'x', 'bai-local', '$namespace_id', '$arch', repeat('a', 72), 1, 'COMPUTE',
	COALESCE(NULLIF(:'labels', 'null'), '{}')::json,
	'{}', ARRAY(SELECT jsonb_array_elements_text(:'cmd'::jsonb)))
RETURNING id;
EOF
}

# configure makes the rows of the cluster and the Storage Proxy through the API and the database.
configure() {
	local token=$1 domain policy storage_policy environment group group_b linked project user viewer volume cred arch k8s_api k8s_ca registry namespace_id image_id jupyter_image_id data_gid
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	domain=$(call_api "$token" POST /domains 201 '{"name":"default"}' | id_of)
	policy=$(call_api "$token" POST /resource-policies 201 '{"name":"local","total_resource_slots":[],"default_for_unspecified":"unlimited"}' | id_of)
	storage_policy=$(call_api "$token" POST /storage-policies 201 '{"name":"local","permissions":["create","modify","delete","mount_in_session","upload_file","download_file"]}' | id_of)
	cred=$(call_api "$token" POST /credentials 201 "$(jq -n --arg t "$BAI_K8S_TOKEN" '{name: "k8s", type: "token", secret: {token: $t}}')" | id_of)
	k8s_api=$BAI_K8S_API_SERVER
	k8s_ca=$(printf '%s' "$BAI_K8S_CA_CERT_BASE64" | base64 -d)
	data_gid=$(shared_data_gid)
	environment=$(call_api "$token" POST /execution-environments 201 "$(jq -n --arg a "$k8s_api" --arg ca "$k8s_ca" --arg c "$cred" \
		--arg n "$namespace" --argjson gid "$data_gid" --arg d "$gpu_driver" --arg i "$entrypoint_image" \
		'{name: "local", kind: "kubernetes", api_address: $a, ca_bundle: $ca, credential_id: $c, namespace: $n, data_gid: $gid, gpu_driver: $d, gpu_device_class: $d, entrypoint_image: $i}')" | id_of)
	# Each resource group selects the nodes of one value of the default node label key: the two nodes
	# of the cluster of k8s-local.sh.
	group=$(call_api "$token" POST /resource-groups 201 "$(jq -n --arg e "$environment" \
		'{name: "default", is_default: true, network_driver: "kubernetes", execution_environment_id: $e, node_label_values: ["kernel"]}')" | id_of)
	group_b=$(call_api "$token" POST /resource-groups 201 "$(jq -n --arg e "$environment" \
		'{name: "kernel-b", network_driver: "kubernetes", execution_environment_id: $e, node_label_values: ["kernel-b"]}')" | id_of)
	project=$(call_api "$token" POST /projects 201 "$(jq -n --arg d "$domain" '{domain_id: $d, name: "default"}')" | id_of)
	for linked in "$group" "$group_b"; do
		call_api "$token" POST /domain-resource-groups/link 200 "$(jq -n --arg d "$domain" --arg g "$linked" '{domain_id: $d, resource_group_id: $g}')" >/dev/null
		call_api "$token" POST /project-resource-groups/link 200 "$(jq -n --arg p "$project" --arg g "$linked" '{project_id: $p, resource_group_id: $g}')" >/dev/null
	done
	user=$(call_api "$token" POST /users 201 "$(jq -n --arg d "$domain" --arg p "$project" --arg r "$policy" --arg e "$user_email" \
		--arg s "$storage_policy" \
		'{domain_id: $d, username: "admin", email: $e, password: "Passw0rd!x", role: "superadmin", project_ids: [$p], resource_policy_id: $r, storage_policy_id: $s}')" | id_of)
	for linked in "$group" "$group_b"; do
		call_api "$token" POST /user-resource-groups/link 200 "$(jq -n --arg u "$user" --arg g "$linked" '{user_id: $u, resource_group_id: $g}')" >/dev/null
	done

	# A plain user in no project: it reads no session until one is shared with it.
	viewer=$(call_api "$token" POST /users 201 "$(jq -n --arg d "$domain" --arg r "$policy" --arg e "$viewer_email" --arg s "$storage_policy" \
		'{domain_id: $d, username: "viewer", email: $e, password: "Passw0rd!x", resource_policy_id: $r, storage_policy_id: $s}')" | id_of)
	# The Manager queries VictoriaLogs through logs-forward.
	call_api "$token" POST /data-sources 201 "$(jq -n --arg u "http://127.0.0.1:$logs_port" \
		'{name: "local", signal: "log", kind: "victorialogs", config: {query_urls: [$u]}}')" >/dev/null
	# A metric query with no data source reads the default one.
	if metrics_on; then
		call_api "$token" POST /data-sources 201 "$(jq -n --arg u "http://127.0.0.1:$metrics_port" \
			'{name: "local-metrics", signal: "metric", kind: "prometheus", config: {query_url: $u}, is_default: true}')" >/dev/null
	fi

	# A service declares a volume; the row stands for the volume of the Storage Proxy. Its id names
	# the PVC of the cluster.
	volume=$BAI_STORAGE_VOLUME_ID
	sql -c "INSERT INTO storage_volumes (id, name) VALUES ('$volume', '$BAI_STORAGE_VOLUME_NAME')"

	arch=$(kc get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}')
	case $arch in
	amd64) arch=x86_64 ;;
	arm64) arch=aarch64 ;;
	esac
	# There is no API that registers an image yet: the row names the kernel image of the cluster. The
	# namespace is global only because the row needs a namespace for its foreign key; the row has no
	# node in the permission graph, so a plain user still gets image_create_forbidden.
	registry=$(call_api "$token" POST /container-registries 201 '{"registry_name":"bai-local","url":"http://localhost","type":"local"}' | id_of)
	namespace_id=$(call_api "$token" POST /container-registry-namespaces 201 "$(jq -n --arg r "$registry" '{registry_id: $r, namespace: "", is_global: true}')" | id_of)
	image_id=$(register_image "$kernel_image" "$namespace_id" "$arch")
	jupyter_image_id=$(register_image "$jupyter_image" "$namespace_id" "$arch")
	{
		printf 'BAI_LOCAL_PROJECT_ID=%s\n' "$project"
		printf 'BAI_LOCAL_USER_ID=%s\n' "$user"
		printf 'BAI_LOCAL_VIEWER_ID=%s\n' "$viewer"
		printf 'BAI_LOCAL_RESOURCE_GROUP_ID=%s\n' "$group"
		printf 'BAI_LOCAL_RESOURCE_GROUP_B_ID=%s\n' "$group_b"
		printf 'BAI_LOCAL_IMAGE_ID=%s\n' "$image_id"
		printf 'BAI_LOCAL_JUPYTER_IMAGE_ID=%s\n' "$jupyter_image_id"
	} >"$stack_dir/ids.env"
}

# write_manager_files writes the Storage Proxies file of the Manager: the address of the client
# listener and the key that signs the file tokens, the one proxy-up made.
write_manager_files() {
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	(
		umask 077
		jq -n --arg n "$BAI_STORAGE_PROXY_NAME" --arg api "$BAI_STORAGE_PROXY_CLIENT_API" --arg v "$BAI_STORAGE_VOLUME_NAME" \
			--arg kid "$BAI_STORAGE_PROXY_FILE_TOKEN_KID" --arg key "$BAI_STORAGE_PROXY_FILE_TOKEN_KEY_BASE64" \
			'{proxies: {($n): {client_api: $api, volumes: [$v], active_kid: $kid, keys: {($kid): $key}}}}' >"$stack_dir/manager-storage-proxies.json"
	)
}

# write_worker_files writes the config files of the worker and stores the worker key of the
# Storage Proxy, encrypted under a key only the worker config holds.
write_worker_files() {
	local kek proxy_id
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	kek=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
	(
		umask 077
		printf '{"write-provider-type":"config","config-provider":{"active-key-id":"local","keys":{"local":"%s"}}}\n' "$kek" >"$stack_dir/key-encryption.json"
		printf '%s\n' "$BAI_STORAGE_PROXY_WORKER_KEY_BASE64" >"$stack_dir/worker-key"
		jq -n --arg id "$BAI_STORAGE_PROXY_ID" --arg api "$BAI_STORAGE_PROXY_API" --arg t "$BAI_STORAGE_PROXY_TOKEN" \
			--argjson uid "$BAI_STORAGE_PROXY_UID" --arg v "$BAI_STORAGE_VOLUME_NAME" \
			'{proxies: {local: {id: $id, api: $api, component_token: $t, requester_uid: $uid, volumes: [$v]}}}' >"$stack_dir/storage-proxies.json"
	)
	proxy_id=$BAI_STORAGE_PROXY_ID
	"$bin_dir/worker" storage-proxy-key put --proxy "$proxy_id" --version 1 --key-file "$stack_dir/worker-key" \
		--storage-proxy-key-encryption-file "$stack_dir/key-encryption.json" >/dev/null
}

# start_worker runs the worker and waits until it has started. The intervals are short, so a vfolder
# or a session does not wait a minute for the next ask.
start_worker() {
	# Made here and not with the other files of the worker: a stack of an earlier script has none, and
	# its smoke starts the worker again.
	[ -s "$stack_dir/gateway-auth.json" ] ||
		jq -n --arg s "$manager_api" --argjson p "$manager_api_port" '{api: {service: $s, port: $p}}' >"$stack_dir/gateway-auth.json"
	start_one worker -acquire-delay 50ms -poll-interval "${BAI_LOCAL_WORKER_POLL_INTERVAL:-1s}" -environments -environments-sync-interval 2s -environments-node-interval 2s \
		-shutdown-timeout 5s -storage-proxies-file "$stack_dir/storage-proxies.json" \
		-storage-proxy-key-encryption-file "$stack_dir/key-encryption.json" \
		-gateway-auth-file "$stack_dir/gateway-auth.json"
	wait_started worker grep -q "worker started" "$stack_dir/worker.log"
}

# address_ready succeeds when the port of the host ($1) answers 404 over TLS to a name of the
# domain ($2) that no route has: the Envoy of the Gateway is reached. The name has two labels under
# the domain because a user can take one label as a subdomain but not a name with a `.`.
address_ready() {
	[ "$(curl -sSk --connect-timeout 2 --max-time 5 --connect-to "::127.0.0.1:$1" -o /dev/null \
		-w '%{http_code}' "https://ready.ready.$2/" 2>/dev/null)" = 404 ]
}

# write_gateway_cert makes a self-signed certificate of the domains of the Gateways and
# applies it to their Secret. The files are replaced after the Secret has the certificate, so a
# failure leaves the expired one and the next `env` tries again.
write_gateway_cert() {
	local key=$stack_dir/gateway.key.new crt=$stack_dir/gateway.crt.new
	(umask 077 && openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=$wildcard_base" \
		-addext "subjectAltName=DNS:*.$gateway_domain_a,DNS:*.$gateway_domain_b,DNS:*.$gateway_domain_auth" -keyout "$key" -out "$crt" 2>/dev/null) ||
		die "make the certificate of the Gateways"
	kc create secret tls "$gateway_secret" -n "$namespace" --cert "$crt" --key "$key" --dry-run=client -o yaml |
		kc apply -f - >/dev/null || die "apply the Secret $gateway_secret"
	mv "$key" "$stack_dir/gateway.key"
	mv "$crt" "$stack_dir/gateway.crt"
}

# renew_gateway_cert makes the certificate again when it is missing, expired or expires within a day.
renew_gateway_cert() {
	! openssl x509 -checkend 86400 -noout -in "$stack_dir/gateway.crt" >/dev/null 2>&1 || return 0
	require openssl
	require kubectl
	echo "making the certificate of the Gateways again" >&2
	write_gateway_cert
}

# add_gateway makes a Gateway of the name with the certificate of write_gateway_cert and a Service
# of the node port, waits until the port of the host answers, and makes an ingress gateway group of
# the same name, the purpose and the domain that the domain and the project of the stack may use.
# It sets created_id to the id of the group and created_gateway_id to that of its ingress gateway.
# Args: token, name, purpose, domain, port, node port.
add_gateway() {
	local token=$1 name=$2 purpose=$3 domain_name=$4 port=$5 node_port=$6
	local envoy domain environment group
	# externalTrafficPolicy Cluster: the mapped port is on the control-plane node, and the Envoy Pod
	# may run on the other one.
	kc apply -f - >/dev/null <<EOF
apiVersion: gateway.envoyproxy.io/v1alpha1
kind: EnvoyProxy
metadata: {name: $name, namespace: $namespace}
spec:
  provider:
    type: Kubernetes
    kubernetes:
      envoyService:
        type: NodePort
        externalTrafficPolicy: Cluster
        patch:
          type: StrategicMerge
          value: {spec: {ports: [{port: 443, nodePort: $node_port}]}}
---
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata: {name: $name, namespace: $namespace}
spec:
  gatewayClassName: eg
  infrastructure:
    parametersRef: {group: gateway.envoyproxy.io, kind: EnvoyProxy, name: $name}
  listeners:
    - {name: https, protocol: HTTPS, port: 443, tls: {certificateRefs: [{name: $gateway_secret}]}}
EOF
	envoy=gateway.envoyproxy.io/owning-gateway-name=$name
	wait_for "the Deployment of the Gateway $name" 180 kc_has deployment -n envoy-gateway-system -l "$envoy"
	kc wait --for=condition=Available deployment -n envoy-gateway-system -l "$envoy" --timeout=180s >/dev/null
	wait_for "the Gateway $name on 127.0.0.1:$port" 120 address_ready "$port" "$domain_name"

	domain=$(sql -c "SELECT domain_id FROM projects WHERE id = '$BAI_LOCAL_PROJECT_ID'")
	environment=$(sql -c "SELECT id FROM execution_environments WHERE name = 'local'")
	group=$(call_api "$token" POST /ingress-gateway-groups 201 "$(jq -n --arg n "$name" --arg d "$domain_name" \
		--arg p "$purpose" '{name: $n, purpose: $p, network: "external", wildcard_domain: $d}')" | id_of) ||
		die "create the ingress gateway group $name"
	created_gateway_id=$(call_api "$token" POST /ingress-gateways 201 "$(jq -n --arg g "$group" --arg e "$environment" --arg n "$namespace" --arg o "$name" \
		'{ingress_gateway_group_id: $g, execution_environment_id: $e, kind: "kubernetes", gateway: {namespace: $n, name: $o}}')" | id_of) ||
		die "create the ingress gateway $name"
	call_api "$token" POST /domain-ingress-gateway-groups/link 200 "$(jq -n --arg d "$domain" --arg g "$group" '{domain_id: $d, ingress_gateway_group_id: $g}')" >/dev/null ||
		die "allow the group $name for the domain"
	call_api "$token" POST /project-ingress-gateway-groups/link 200 "$(jq -n --arg p "$BAI_LOCAL_PROJECT_ID" --arg g "$group" '{project_id: $p, ingress_gateway_group_id: $g}')" >/dev/null ||
		die "allow the group $name for the project"
	created_id=$group
}

# wait_gateway_auth waits until the worker has applied the ext_authz settings of the Gateway of the
# ingress gateway. Args: token, ingress gateway id.
wait_gateway_auth() {
	local token=$1 id=$2 body state=
	for _ in $(seq 1 240); do
		body=$(call_api "$token" GET "/ingress-gateways/$id" 200) || die "read the ingress gateway $id"
		state=$(jq -r '.auth_state // ""' <<<"$body")
		case $state in
		applied) return 0 ;;
		failed) die "the ext_authz settings of the Gateway failed: $(jq -r '.auth_failure_reason // ""' <<<"$body")" ;;
		esac
		sleep 0.5
	done
	die "timed out waiting for the ext_authz settings of the Gateway (auth_state $state): $(jq -r '.auth_failure_reason // ""' <<<"$body")"
}

# add_gateways makes the two public Gateways and the authenticated one of the stack. The id of a
# group is written when its Gateway is ready. Args: token.
add_gateways() {
	# shellcheck disable=SC1091
	. "$stack_dir/ids.env"
	write_gateway_cert
	add_gateway "$1" local-public-a public "$gateway_domain_a" "$gateway_port" "$gateway_node_port"
	printf 'BAI_LOCAL_GATEWAY_GROUP_A_ID=%s\n' "$created_id" >>"$stack_dir/ids.env"
	add_gateway "$1" local-public-b public "$gateway_domain_b" "$gateway_b_port" "$gateway_b_node_port"
	printf 'BAI_LOCAL_GATEWAY_GROUP_B_ID=%s\n' "$created_id" >>"$stack_dir/ids.env"
	# A Gateway of its own: the public apps of a Gateway with ext_authz settings answer 401.
	add_gateway "$1" local-authenticated authenticated "$gateway_domain_auth" "$gateway_auth_port" "$gateway_auth_node_port"
	wait_gateway_auth "$1" "$created_gateway_id"
	printf 'BAI_LOCAL_GATEWAY_GROUP_AUTH_ID=%s\n' "$created_id" >>"$stack_dir/ids.env"
}

up() {
	local admin_token user_token viewer_token
	require docker
	require kind
	require kubectl
	require go
	require curl
	require jq
	require openssl
	require psql
	require uuidgen
	validate
	[[ -z $node_metrics || -n $metrics ]] || die "BAI_K8S_NODE_METRICS=1 needs BAI_K8S_METRICS=1"
	preflight
	mkdir -p "$state_dir"
	mkdir -p "$stack_dir"
	chmod 700 "$stack_dir"
	: >"$stack_dir/up"
	[ -z "$metrics" ] || : >"$stack_dir/metrics"
	[ -z "$node_metrics" ] || : >"$stack_dir/node-metrics"

	BAI_K8S_PORT_MAPPINGS="$gateway_port:$gateway_node_port $gateway_b_port:$gateway_b_node_port $gateway_auth_port:$gateway_auth_node_port" \
		"$k8s_local" up
	"$k8s_local" proxy-up
	# The service account token of the cluster is the credential of the execution environment: keep
	# it valid for the days the stack runs.
	(umask 077 && BAI_K8S_TOKEN_TTL=${BAI_K8S_TOKEN_TTL:-720h} "$k8s_local" env >"$stack_dir/k8s.env")
	build_kernel_image
	build_jupyter_image
	build_entrypoint_image
	start_db
	build_binaries
	"$bin_dir/manager" migrate up | tail -n 1
	bootstrap
	# The role presets give the users of a domain and a project their permissions when they are made.
	"$bin_dir/manager" seed apply "$repo_root/seeds/manager" >/dev/null
	write_worker_files
	write_manager_files
	start_logs_forward
	if metrics_on; then
		start_metrics_forward
	fi

	# The Manager runs first, so the superadmin token can configure the rows through the API.
	BACKEND_AI_STORAGE_PROXIES_FILE=$stack_dir/manager-storage-proxies.json \
		start_one manager -listen "127.0.0.1:$manager_port" -shutdown-timeout 5s
	wait_started manager grep -q "manager started" "$stack_dir/manager.log"
	admin_token=$(issue_token "$setup_email" setup)
	configure "$admin_token"
	start_worker

	user_token=$(issue_token "$user_email" local)
	(umask 077 && printf '%s\n' "$user_token" >"$stack_dir/user.token")
	viewer_token=$(issue_token "$viewer_email" viewer)
	(umask 077 && printf '%s\n' "$viewer_token" >"$stack_dir/viewer.token")
	start_manager_api
	add_gateways "$user_token"
	echo "the stack is up"
	echo "  api:   $api"
	echo "  user:  $user_email"
	echo "  token: $user_token"
	echo "  logs:  http://127.0.0.1:$logs_port (VictoriaLogs)"
	echo "  addresses: https://<name>.$gateway_domain_a on 127.0.0.1:$gateway_port, https://<name>.$gateway_domain_b on 127.0.0.1:$gateway_b_port"
	echo "  authenticated addresses: https://<name>.$gateway_domain_auth on 127.0.0.1:$gateway_auth_port"
	if metrics_on; then
		echo "  metrics: http://127.0.0.1:$metrics_port (VictoriaMetrics)"
	fi
	echo "  next:  $0 smoke   (or curl -H 'Authorization: Bearer <token>' $api/sessions)"
}

down() {
	validate
	require docker
	[ -e "$stack_dir/up" ] || die "no stack of this script for the cluster $cluster ($stack_dir/up): nothing is removed"
	stop_one manager
	stop_one worker
	stop_one logs-forward
	stop_one metrics-forward
	# The forwards to the Gateways of a stack that an earlier version of this script made.
	stop_one gateway-a-forward
	stop_one gateway-b-forward
	stop_one gateway-authenticated-forward
	if db_exists; then
		docker rm -f -v "$db_name" >/dev/null
	fi
	if docker image inspect "$kernel_image" >/dev/null 2>&1; then
		docker rmi "$kernel_image" >/dev/null
	fi
	if docker image inspect "$jupyter_image" >/dev/null 2>&1; then
		docker rmi "$jupyter_image" >/dev/null
	fi
	if docker image inspect "$entrypoint_image" >/dev/null 2>&1; then
		docker rmi "$entrypoint_image" >/dev/null
	fi
	if docker image inspect "$manager_image" >/dev/null 2>&1; then
		docker rmi "$manager_image" >/dev/null
	fi
	"$k8s_local" down
	rm -rf "$stack_dir"
	rmdir "$state_dir" 2>/dev/null || true
	rmdir "$cache_root" 2>/dev/null || true
}

status() {
	validate
	local name names="manager worker logs-forward" gateway port domain
	if metrics_on; then
		names="$names metrics-forward"
	fi
	for name in $names; do
		if pid_running "$name"; then
			echo "$name: running (pid $(cat "$stack_dir/$name.pid"))"
		else
			echo "$name: not running"
		fi
	done
	for gateway in "local-public-a $gateway_port $gateway_domain_a" "local-public-b $gateway_b_port $gateway_domain_b" \
		"local-authenticated $gateway_auth_port $gateway_domain_auth"; do
		read -r name port domain <<<"$gateway"
		if address_ready "$port" "$domain"; then
			echo "$name: ready (127.0.0.1:$port)"
		else
			echo "$name: not ready (127.0.0.1:$port)"
		fi
	done
	if db_running; then
		echo "database: container $db_name"
	else
		echo "database: none"
	fi
	if node_metrics_on; then
		echo "node metrics: on"
	fi
	if cluster_exists; then
		echo "cluster: $cluster"
		if [ "$(kc get deployment "$manager_api" -n "$namespace" -o jsonpath='{.status.readyReplicas}' 2>/dev/null)" = 1 ]; then
			echo "manager-api: running (Deployment $manager_api)"
		else
			echo "manager-api: not running"
		fi
	else
		echo "cluster: none"
	fi
}

# require_address stops when the address of the Gateway ($1) does not answer on the port ($2).
require_address() {
	address_ready "$2" "$3" || die "the address of $1 does not answer on 127.0.0.1:$2: see $0 status"
}

user_token() {
	[ -f "$stack_dir/user.token" ] || die "the stack is not up (no $stack_dir/user.token)"
	cat "$stack_dir/user.token"
}

print_env() {
	validate
	# Fails before anything is made or printed when the stack is not up, or when `up` did not finish
	# the Gateways (it failed, or an earlier script made the stack): ids.env has the id of the group
	# of each finished one.
	user_token >/dev/null
	if ! grep -q '^BAI_LOCAL_GATEWAY_GROUP_A_ID=.' "$stack_dir/ids.env" 2>/dev/null ||
		! grep -q '^BAI_LOCAL_GATEWAY_GROUP_B_ID=.' "$stack_dir/ids.env" 2>/dev/null ||
		! grep -q '^BAI_LOCAL_GATEWAY_GROUP_AUTH_ID=.' "$stack_dir/ids.env" 2>/dev/null; then
		die "the stack has not all its Gateways: run $0 down, then $0 up"
	fi
	renew_gateway_cert
	require_address local-public-a "$gateway_port" "$gateway_domain_a"
	require_address local-public-b "$gateway_b_port" "$gateway_domain_b"
	require_address local-authenticated "$gateway_auth_port" "$gateway_domain_auth"
	printf 'BAI_LOCAL_API=%s\n' "$api"
	printf 'BAI_LOCAL_TOKEN=%s\n' "$(user_token)"
	# A stack made before `up` added the viewer has no token of one.
	[ ! -s "$stack_dir/viewer.token" ] || printf 'BAI_LOCAL_VIEWER_TOKEN=%s\n' "$(cat "$stack_dir/viewer.token")"
	printf 'BAI_LOCAL_ADDRESS_CA=%q\n' "$stack_dir/gateway.crt"
	printf 'BAI_LOCAL_ADDRESS_A_DOMAIN=%s\n' "$gateway_domain_a"
	printf 'BAI_LOCAL_ADDRESS_A_PORT=%s\n' "$gateway_port"
	printf 'BAI_LOCAL_ADDRESS_B_DOMAIN=%s\n' "$gateway_domain_b"
	printf 'BAI_LOCAL_ADDRESS_B_PORT=%s\n' "$gateway_b_port"
	printf 'BAI_LOCAL_ADDRESS_AUTH_DOMAIN=%s\n' "$gateway_domain_auth"
	printf 'BAI_LOCAL_ADDRESS_AUTH_PORT=%s\n' "$gateway_auth_port"
}

new_token() {
	validate
	pid_running manager || die "the stack is not up"
	issue_token "$user_email" extra
}

# --- smoke ---

smoke_fail() {
	echo "smoke: FAIL: $*" >&2
	exit 1
}

# poll_until runs the command every second up to the tries and returns its result.
poll_until() {
	local what=$1 tries=$2
	shift 2
	for _ in $(seq 1 "$tries"); do
		if "$@" >/dev/null 2>&1; then
			return 0
		fi
		sleep 1
	done
	smoke_fail "timed out waiting for $what"
}

state_is() {
	curl_api "$token" GET "$1" >/dev/null
	[ "$(jq -r .state "$stack_dir/last.json")" = "$2" ]
}

status_is() {
	[ "$(curl_api "$token" GET "$1")" = "$2" ]
}

# session_body is the body of a session of the vfolder (none when empty) that asks for the extra
# slot (none when empty) with the quantity.
session_body() {
	local name=$1 vfolder=$2 slot=${3:-} quantity=${4:-}
	jq -n --arg n "$name" --arg p "$BAI_LOCAL_PROJECT_ID" --arg u "$BAI_LOCAL_USER_ID" --arg i "$BAI_LOCAL_IMAGE_ID" \
		--arg v "$vfolder" --arg m "$mount_path" --arg s "$slot" --arg q "$quantity" '
		{project_id: $p, user_id: $u, name: $n, image_id: $i, cluster_size: 1,
		 resources: ([{slot_name: "cpu", quantity: "0.1"}, {slot_name: "mem", quantity: "67108864"}]
		   + (if $s == "" then [] else [{slot_name: $s, quantity: $q}] end))}
		+ (if $v == "" then {} else {mounts: [{vfolder_id: $v, mount_destination: $m, mount_permission: "read_write"}]} end)'
}

kernel_pod() {
	kc get pods -n "$namespace" -l "backend.ai/session-id=$1" -o jsonpath='{.items[0].metadata.name}'
}

# The sessions and vfolders of a smoke run that are not ended yet, ids separated by a space.
smoke_sessions=
smoke_vfolders=
# The deployments of a smoke run that are not terminated yet.
smoke_deployments=
# The Pods a smoke run made itself and has not deleted yet.
smoke_pods=
# The projects a smoke run joined the user of the stack to and has not left yet.
smoke_joined_projects=
# The networks of a smoke run that are not purged yet.
smoke_networks=
# The execution environment of a smoke run whose network isolation is switched off.
smoke_isolation_off=
# The id the last isolation_session or isolation_network made. They set it instead of printing it:
# a command substitution would drop what they add to the lists above.
created_id=
# The name of the address of the app the last start_app started.
app_subdomain=

# smoke_cleanup ends what a failed run left: it starts the worker when a run left none, switches the
# network isolation on again, terminates the deployments and the sessions, leaves the joined
# projects, purges the networks and deletes and purges the vfolders. Errors are ignored. With no
# Manager it only prints what is left of the API and deletes the Pods of the run.
smoke_cleanup() {
	local id ids left
	# They need no Manager.
	for id in $smoke_pods; do
		kc delete pod "$id" -n "$namespace" --ignore-not-found --wait=false >/dev/null || true
	done
	left="isolation-off:$smoke_isolation_off deployments:$smoke_deployments sessions:$smoke_sessions"
	left="$left projects:$smoke_joined_projects networks:$smoke_networks vfolders:$smoke_vfolders"
	ids="$smoke_isolation_off$smoke_deployments$smoke_sessions$smoke_joined_projects$smoke_networks$smoke_vfolders"
	if ! pid_running manager; then
		[ -z "${ids// /}" ] || echo "smoke: the manager is not running, the API is not cleaned up; left: $left" >&2
		return 0
	fi
	if ! pid_running worker; then
		echo "smoke: starting the worker again" >&2
		(start_worker) || true
	fi
	if [ -z "${ids// /}" ]; then
		return 0
	fi
	echo "smoke: cleaning up: $left" >&2
	if [ -n "$smoke_isolation_off" ]; then
		curl_api "$token" PATCH "/execution-environments/$smoke_isolation_off" '{"network_isolation":true}' >/dev/null || true
	fi
	for id in $smoke_deployments; do
		curl_api "$token" POST "/deployments/$id/terminate" '{}' >/dev/null || true
	done
	for id in $smoke_deployments; do
		poll_quiet 120 deployment_ended "$id" || true
		# The model folder is purged below: the purge is a conflict until the state is terminated.
		poll_quiet 120 state_is "/deployments/$id" terminated || true
	done
	for id in $smoke_sessions; do
		curl_api "$token" POST "/sessions/$id/terminate" '{}' >/dev/null || true
	done
	for id in $smoke_sessions; do
		poll_quiet 60 state_is "/sessions/$id" terminated || true
	done
	for id in $smoke_joined_projects; do
		project_membership "$id" leave >/dev/null || true
	done
	for id in $smoke_networks; do
		curl_api "$token" POST "/networks/$id/purge" >/dev/null || true
	done
	for id in $smoke_networks; do
		poll_quiet 90 network_gone "$id" || true
	done
	for id in $smoke_vfolders; do
		curl_api "$token" POST "/vfolders/$id/delete" >/dev/null || true
		curl_api "$token" POST "/vfolders/$id/purge" >/dev/null || true
	done
}

poll_quiet() {
	local tries=$1
	shift
	for _ in $(seq 1 "$tries"); do
		if "$@" >/dev/null 2>&1; then
			return 0
		fi
		sleep 1
	done
	return 1
}

# smoke_entrypoint_read_only checks that no process in the kernel of the pod can change the kernel
# entrypoint, neither one of the user nor one of root (sudo): a write, a removal, a rename and a
# new file fail, and the files are the same after.
smoke_entrypoint_read_only() {
	local pod=$1 user attempt want out before after
	before=$(kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- sha256sum "$entrypoint_dir/entrypoint" "$entrypoint_dir/ttyd") ||
		smoke_fail "read the kernel entrypoint"
	for user in work root; do
		# The mode of the files may refuse the user before the read-only mount does. The write is to
		# ttyd: the running entrypoint refuses one with "Text file busy" on any mount.
		want="Read-only file system"
		[ "$user" = root ] || want="$want|Permission denied"
		for attempt in "echo x >>$entrypoint_dir/ttyd" "rm -f $entrypoint_dir/entrypoint" \
			"mv $entrypoint_dir/ttyd $entrypoint_dir/moved" "touch $entrypoint_dir/new"; do
			! out=$(kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- su "$user" -c "$attempt" 2>&1) ||
				smoke_fail "$user changed the kernel entrypoint: $attempt"
			grep -qE "$want" <<<"$out" || smoke_fail "'$attempt' of $user failed for another reason: $out"
			echo "  $user: $attempt: ${out%%$'\n'*}"
		done
	done
	after=$(kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- sha256sum "$entrypoint_dir/entrypoint" "$entrypoint_dir/ttyd") ||
		smoke_fail "read the kernel entrypoint"
	[ "$after" = "$before" ] || smoke_fail "the kernel entrypoint changed"
	echo "the kernel entrypoint cannot be changed in the kernel"
}

# smoke_setup reads what `up` left and sets the cleanup of a run.
smoke_setup() {
	token=$(user_token)
	# shellcheck disable=SC1091
	. "$stack_dir/ids.env"
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	require jq
	require curl
	require psql
	require kubectl
	require unzip
	trap smoke_cleanup EXIT
}

smoke_address() {
	smoke_setup
	smoke_session_address "$(date +%s)-$RANDOM"
}

smoke() {
	local vfolder session dir pod file bad rel sfx
	smoke_setup
	sfx=$(date +%s)-$RANDOM

	bad=$(curl_api "bad-token" GET /sessions)
	[ "$bad" = 401 ] || smoke_fail "a wrong token got $bad, want 401"
	echo "wrong token: 401"

	vfolder=$(call_api "$token" POST /vfolders 201 "$(jq -n --arg n "data-$sfx" --arg p "$BAI_LOCAL_PROJECT_ID" --arg v "$BAI_STORAGE_VOLUME_ID" \
		'{name: $n, project_id: $p, storage_volume_id: $v, default_mount_permission: "read_write"}')" | id_of) || smoke_fail "create the vfolder"
	smoke_vfolders="$smoke_vfolders $vfolder"
	poll_until "the vfolder to be ready" 40 state_is "/vfolders/$vfolder" ready
	rel=$(sql -c "SELECT COALESCE(relative_path, '') FROM vfolders WHERE id = '$vfolder'")
	[ -n "$rel" ] || smoke_fail "the vfolder has no relative path"
	dir=$BAI_STORAGE_VOLUME_DIR/$rel
	[ -d "$dir" ] || smoke_fail "the directory of the vfolder is not on the storage: $dir"
	echo "vfolder $vfolder: ready, directory $dir"

	session=$(call_api "$token" POST /sessions 201 "$(session_body "writer-$sfx" "$vfolder")" | id_of) || smoke_fail "create the session"
	smoke_sessions="$smoke_sessions $session"
	poll_until "the session to be running" 90 state_is "/sessions/$session" running
	echo "session $session: running"
	pod=$(kernel_pod "$session")
	kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- sh -c "echo hello > $mount_path/hello.txt" || smoke_fail "write a file in the kernel"
	file=$dir/hello.txt
	poll_until "the file on the storage" 20 test -f "$file"
	[ "$(cat "$file")" = hello ] || smoke_fail "$file does not hold hello"
	echo "file written in the kernel is on the storage: $file"
	smoke_entrypoint_read_only "$pod"
	smoke_files "$vfolder" "$dir"

	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the session"
	poll_until "the session to be terminated" 90 state_is "/sessions/$session" terminated
	smoke_sessions=${smoke_sessions/ $session/}
	echo "session $session: terminated"

	call_api "$token" POST "/vfolders/$vfolder/delete" 200 >/dev/null || smoke_fail "delete the vfolder"
	call_api "$token" POST "/vfolders/$vfolder/purge" 202 >/dev/null || smoke_fail "purge the vfolder"
	poll_until "the vfolder to be gone" 40 status_is "/vfolders/$vfolder" 404
	poll_until "the directory of the vfolder to be deleted" 40 test ! -e "$dir"
	smoke_vfolders=${smoke_vfolders/ $vfolder/}
	echo "vfolder $vfolder: deleted and purged, directory removed"

	smoke_resource_group "rg-default-$sfx" "$BAI_LOCAL_RESOURCE_GROUP_ID" kernel
	smoke_resource_group "rg-kernel-b-$sfx" "$BAI_LOCAL_RESOURCE_GROUP_B_ID" kernel-b
	smoke_gpu_session "gpu-mem-$sfx" cuda.mem 2147483648 2147483648
	smoke_gpu_session "gpu-device-$sfx" cuda.device 1 "$(to_bytes "$(device_memory)")"
	smoke_batch "batch-ok-$sfx" 0
	smoke_batch "batch-fail-$sfx" 3
	smoke_session_logs "$sfx"
	if metrics_on; then
		smoke_session_metrics "$sfx"
	fi
	smoke_environment_settings
	smoke_isolation "$sfx"
	smoke_cluster "cluster-$sfx" size
	smoke_cluster "groups-$sfx" groups
	smoke_deployment "deploy-$sfx"
	smoke_session_address "$sfx"
	smoke_apps "apps-$sfx"
	echo "smoke: ok (the API calls are those of the stack user; of the permission paths of plain users, those of session logs are checked)"
}

# curl_files sends a request to the client listener of the Storage Proxy with the file token, keeps
# the body in $stack_dir/last.json and fails unless the status is the wanted one.
# usage: curl_files <file token> <method> <url> <want> [json body]
curl_files() {
	local file_token=$1 method=$2 url=$3 want=$4 body=${5:-} got
	local args=(-sS --connect-timeout 5 --max-time 30 -o "$stack_dir/last.json" -w '%{http_code}' -X "$method" -H "Authorization: Bearer $file_token")
	if [ -n "$body" ]; then
		args+=(-H 'Content-Type: application/json' --data "$body")
	fi
	got=$(curl "${args[@]}" "$url")
	if [ "$got" != "$want" ]; then
		echo "$method ${url%%\?*}: $got, want $want: $(cat "$stack_dir/last.json")" >&2
		return 1
	fi
}

# tus_upload sends a tus request with the file token and prints the status; the response headers are
# in $stack_dir/last.headers and the body in $stack_dir/last.json.
# usage: tus_upload <file token> <method> <url> [curl args]
tus_upload() {
	local file_token=$1 method=$2 url=$3
	shift 3
	local verb=(-X "$method")
	[ "$method" != HEAD ] || verb=(-I)
	curl -sS --connect-timeout 5 --max-time 60 "${verb[@]}" -D "$stack_dir/last.headers" -o "$stack_dir/last.json" -w '%{http_code}' \
		-H "Authorization: Bearer $file_token" -H 'Tus-Resumable: 1.0.0' "$@" "$url"
}

# tus_header prints a header of the last tus response.
tus_header() {
	awk -v name="$1:" 'tolower($1) == tolower(name) { sub(/\r$/, "", $2); print $2 }' "$stack_dir/last.headers"
}

# smoke_upload uploads a file of 4 MiB into the vfolder, cuts the first request midway, continues it
# with a new token and compares the download.
smoke_upload() {
	local vfolder=$1 dir=$2 issued file_token base url got size=4194304
	local source=$stack_dir/upload.bin
	head -c "$size" /dev/urandom >"$source"
	issued=$(call_api "$token" POST "/vfolders/$vfolder/file-token" 200 '{"operations":["upload","download"]}') || smoke_fail "issue an upload token"
	file_token=$(jq -er .token <<<"$issued")
	base=$(jq -er .url <<<"$issued")/v1

	got=$(tus_upload "$file_token" POST "$base/uploads" -H "Upload-Length: $size" -H "Upload-Metadata: path $(printf upload.bin | base64)")
	[ "$got" = 201 ] || smoke_fail "create an upload: $got $(cat "$stack_dir/last.json")"
	url=$base/$(tus_header Location)

	# 1 MiB a second for 2 seconds, then the client gives up.
	head -c "$size" "$source" | curl -sS --limit-rate 1M --max-time 2 -X PATCH -o /dev/null -H "Authorization: Bearer $file_token" \
		-H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' -H 'Content-Type: application/offset+octet-stream' \
		--data-binary @- "$url" >/dev/null 2>&1 && smoke_fail "the cut upload ended by itself"
	[ ! -e "$dir/upload.bin" ] || smoke_fail "the file is visible before it is complete"
	file_token=$(call_api "$token" POST "/vfolders/$vfolder/file-token" 200 '{"operations":["upload","download"]}' | jq -er .token) || smoke_fail "issue another upload token"
	poll_until "the cut request to be over" 40 tus_resume "$file_token" "$url" "$source" "$size"
	got=$(tus_header Upload-Offset)
	[ "$got" = "$size" ] || smoke_fail "the resumed upload ends at $got, want $size"

	curl -sS --connect-timeout 5 --max-time 60 -o "$stack_dir/download.bin" -H "Authorization: Bearer $file_token" "$base/files/content?path=upload.bin"
	cmp -s "$source" "$stack_dir/download.bin" || smoke_fail "the download differs from the uploaded file"
	cmp -s "$source" "$dir/upload.bin" || smoke_fail "the file on the storage differs from the uploaded file"
	rm -f "$source" "$stack_dir/download.bin" "$dir/upload.bin"
	echo "vfolder $vfolder: uploaded, cut midway, resumed with a new token and downloaded"
}

# tus_resume reads the offset of an upload and sends the rest of the file.
# usage: tus_resume <file token> <upload url> <source file> <size>
tus_resume() {
	local file_token=$1 url=$2 source=$3 size=$4 offset
	[ "$(tus_upload "$file_token" HEAD "$url")" = 200 ] || return 1
	offset=$(tus_header Upload-Offset)
	[ "$offset" -gt 0 ] && [ "$offset" -lt "$size" ] || return 1
	[ "$(tail -c +$((offset + 1)) "$source" | tus_upload "$file_token" PATCH "$url" -H "Upload-Offset: $offset" \
		-H 'Content-Type: application/offset+octet-stream' --data-binary @-)" = 204 ]
}

# smoke_files asks a file token of the vfolder and lists, makes a directory, renames, downloads one
# file and a zip and deletes with it on the Storage Proxy. The vfolder holds hello.txt and its folder
# is $2.
smoke_files() {
	local vfolder=$1 dir=$2 issued file_token files got
	issued=$(call_api "$token" POST "/vfolders/$vfolder/file-token" 200 '{"operations":["list","download","mkdir","rename","delete"]}') || smoke_fail "issue a file token"
	file_token=$(jq -er .token <<<"$issued")
	files=$(jq -er .url <<<"$issued")/v1/files

	curl_files "$file_token" GET "$files" 200 || smoke_fail "list the files"
	jq -e 'any(.entries[]; .name == "hello.txt")' "$stack_dir/last.json" >/dev/null || smoke_fail "the listing has no hello.txt"
	curl_files "$file_token" POST "$files/mkdir" 204 '{"path":"smoke"}' || smoke_fail "make a directory"
	curl_files "$file_token" POST "$files/rename" 204 '{"path":"hello.txt","new_path":"smoke/hello.txt"}' || smoke_fail "rename a file"
	[ -f "$dir/smoke/hello.txt" ] || smoke_fail "the renamed file is not on the storage"

	curl_files "$file_token" GET "$files/content?path=smoke/hello.txt" 200 || smoke_fail "download a file"
	[ "$(cat "$stack_dir/last.json")" = hello ] || smoke_fail "the download does not hold hello"
	got=$(curl -sS --connect-timeout 5 --max-time 30 -r 1-3 -w ' %{http_code}' "$files/content?path=smoke/hello.txt&token=$file_token")
	[ "$got" = "ell 206" ] || smoke_fail "the range download with the token in the query got '$got', want 'ell 206'"

	smoke_archive "$file_token" "${files%/files}/archives" "$dir"

	curl_files "$file_token" DELETE "$files?path=smoke&recursive=true" 204 || smoke_fail "delete a directory"
	[ ! -e "$dir/smoke" ] || smoke_fail "the deleted directory is on the storage"
	echo "vfolder $vfolder: listed, made a directory, renamed, downloaded and deleted with a file token"
	smoke_upload "$vfolder" "$dir"
}

# smoke_archive downloads a directory and files of the vfolder folder ($3) as one zip and compares
# the unpacked files. The folder holds smoke/hello.txt.
# usage: smoke_archive <file token> <archives url> <folder>
smoke_archive() {
	local file_token=$1 url=$2 dir=$3 out=$stack_dir/unzipped
	mkdir -p "$dir/zip/sub" "$dir/zip/empty"
	printf 'one\n' >"$dir/zip/sub/한글 파일.txt"
	printf 'two\n' >"$dir/two.txt"
	curl_files "$file_token" GET "$url?path=zip&path=smoke/hello.txt&path=two.txt" 200 || smoke_fail "download a zip"
	rm -rf "$out"
	unzip -q "$stack_dir/last.json" -d "$out" || smoke_fail "unzip the archive"
	diff -r "$dir/zip" "$out/zip" || smoke_fail "the directory of the zip differs"
	cmp "$dir/smoke/hello.txt" "$out/hello.txt" || smoke_fail "hello.txt of the zip differs"
	cmp "$dir/two.txt" "$out/two.txt" || smoke_fail "two.txt of the zip differs"
	rm -rf "$out" "$dir/zip" "$dir/two.txt"
	echo "a directory and two files: downloaded as a zip and compared"
}

# smoke_environment_settings reads the GPU and Pod settings of the execution environment of the
# cluster through the API, changes one and clears it, and sends a value the api refuses. The value
# it sets is the default of the runtime, so the sessions are not affected.
smoke_environment_settings() {
	local id got
	id=$(sql -c "SELECT id FROM execution_environments WHERE name = 'local'")
	got=$(call_api "$token" GET "/execution-environments/$id" 200 | jq -r '.gpu_driver // ""') || smoke_fail "read the execution environment"
	[ "$got" = "$gpu_driver" ] || smoke_fail "the execution environment has the GPU driver '$got', want $gpu_driver"
	got=$(call_api "$token" PATCH "/execution-environments/$id" 200 '{"cluster_domain":"cluster.local"}' | jq -r '.cluster_domain // ""') || smoke_fail "set the cluster domain"
	[ "$got" = cluster.local ] || smoke_fail "the update answers the cluster domain '$got', want cluster.local"
	got=$(call_api "$token" GET "/execution-environments/$id" 200 | jq -r '.cluster_domain // ""') || smoke_fail "read the execution environment"
	[ "$got" = cluster.local ] || smoke_fail "the environment has the cluster domain '$got', want cluster.local"
	call_api "$token" PATCH "/execution-environments/$id" 400 '{"gpu_driver":"Not A Driver"}' >/dev/null || smoke_fail "the api accepted an invalid GPU driver"
	call_api "$token" PATCH "/execution-environments/$id" 400 '{"gpu_memory_capacity":"not-an-identifier"}' >/dev/null || smoke_fail "the api accepted a device name that is not an identifier"
	got=$(call_api "$token" PATCH "/execution-environments/$id" 200 '{"cluster_domain":null}' | jq -r '.cluster_domain // "none"') || smoke_fail "clear the cluster domain"
	[ "$got" = none ] || smoke_fail "the cluster domain is '$got' after the clear, want none"
	echo "execution environment $id: GPU driver $gpu_driver, a setting changed and cleared, invalid values rejected"
}

# net_listen starts a listener on the port 9000 in the kernel of the pod: it answers `hello` to
# every connection, and a loop makes it listen again.
net_listen() {
	kc --request-timeout=30s exec -n "$namespace" "$1" -c kernel -- sh -c 'nohup sh -c "while true; do echo hello | nc -l -p 9000; done" >/dev/null 2>&1 &'
}

# net_reach succeeds when the kernel of the pod ($1) connects to the port 9000 of the address ($2).
net_reach() {
	[ "$(kc --request-timeout=30s exec -n "$namespace" "$1" -c kernel -- sh -c "echo | nc -w 3 $2 9000" 2>/dev/null)" = hello ]
}

# net_blocked succeeds when two connections fail; the caller checks that the listener answers on its own pod.
net_blocked() {
	! net_reach "$1" "$2" && ! net_reach "$1" "$2"
}

pod_ip() {
	kc get pod "$1" -n "$namespace" -o jsonpath='{.status.podIP}'
}

# project_membership adds the user of the stack to the project ($1) or removes it ($2: join or
# leave).
project_membership() {
	call_api "$token" POST "/projects/$1/users/$2" 200 "$(jq -n --arg u "$BAI_LOCAL_USER_ID" '{user_ids: [$u]}')"
}

# isolation_session creates a session of one kernel, on the network ($2, none when empty) and in the
# project ($3, the project of the stack when empty), waits for it to run and sets created_id.
isolation_session() {
	local name=$1 net=${2:-} project=${3:-$BAI_LOCAL_PROJECT_ID} body id
	body=$(session_body "$name" "" | jq --arg n "$net" --arg p "$project" '(.project_id = $p) | if $n == "" then . else . + {network_id: $n} end')
	id=$(call_api "$token" POST /sessions 201 "$body" | id_of) || smoke_fail "create the session $name"
	smoke_sessions="$smoke_sessions $id"
	poll_until "the session $name to be running" 90 state_is "/sessions/$id" running
	created_id=$id
}

# isolation_network creates a network (the scope $2 is left out when empty), waits for it to be ready
# and sets created_id.
isolation_network() {
	local name=$1 scope=${2:-} id
	id=$(call_api "$token" POST /networks 202 "$(jq -n --arg n "$name" --arg p "$BAI_LOCAL_PROJECT_ID" --arg s "$scope" \
		'{project_id: $p, name: $n} + (if $s == "" then {} else {allowed_scope: $s} end)')" | id_of) || smoke_fail "create the network $name"
	smoke_networks="$smoke_networks $id"
	poll_until "the network $name to be ready" 60 state_is "/networks/$id" ready
	created_id=$id
}

# smoke_isolation checks the isolation of the kernel Pods: a session without a network accepts no
# connection of another session, the members of an isolated network reach each other and nobody
# else does, a network of the scope project also accepts the kernels of its project and not those of
# another project, the change of the scope follows, the api refuses a scope it does not know, and an
# execution environment with the isolation off has no NetworkPolicy.
smoke_isolation() {
	local sfx=$1 domain other env_id net_i net_p a1 a2 b1 b2 c1 x pa1 pb1 pc1 got id cs cp1 cp2 cip
	domain=$(sql -c "SELECT domain_id FROM projects WHERE id = '$BAI_LOCAL_PROJECT_ID'")
	other=$(call_api "$token" POST /projects 201 "$(jq -n --arg d "$domain" --arg n "iso-$sfx" '{domain_id: $d, name: $n}')" | id_of) || smoke_fail "create the other project"
	# Join before the link: after the link the join of a user of the resource group changes nothing.
	got=$(project_membership "$other" join | jq -r '.changed_user_ids | length') || smoke_fail "join the other project"
	[ "$got" = 1 ] || smoke_fail "the join of the other project changed $got users, want 1"
	smoke_joined_projects="$smoke_joined_projects $other"
	call_api "$token" POST /project-resource-groups/link 200 "$(jq -n --arg p "$other" --arg g "$BAI_LOCAL_RESOURCE_GROUP_ID" '{project_id: $p, resource_group_id: $g}')" >/dev/null || smoke_fail "link the other project"

	got=$(kc get networkpolicy -n "$namespace" -o jsonpath='{.items[*].metadata.name}')
	for id in bai-kernel-deny bai-kernel-gateway bai-replica-gateway bai-collector; do
		[[ " $got " == *" $id "* ]] || smoke_fail "the NetworkPolicy $id is not in the namespace ($got)"
	done

	# Two sessions without a network.
	isolation_session "iso-a1-$sfx"
	a1=$created_id
	isolation_session "iso-a2-$sfx"
	a2=$created_id
	net_listen "$(kernel_pod "$a1")"
	pa1=$(pod_ip "$(kernel_pod "$a1")")
	poll_until "the listener of $a1" 30 net_reach "$(kernel_pod "$a1")" 127.0.0.1
	net_blocked "$(kernel_pod "$a2")" "$pa1" || smoke_fail "a session without a network accepted the connection of another session"
	poll_until "the listener of $a1" 30 net_reach "$(kernel_pod "$a1")" 127.0.0.1
	echo "isolation: a session without a network accepts no connection of another session"

	# An isolated network.
	isolation_network "iso-i-$sfx"
	net_i=$created_id
	[ "$(jq -r .allowed_scope "$stack_dir/last.json")" = isolated ] || smoke_fail "the network $net_i has the scope '$(jq -r .allowed_scope "$stack_dir/last.json")', want isolated"
	isolation_session "iso-b1-$sfx" "$net_i"
	b1=$created_id
	isolation_session "iso-b2-$sfx" "$net_i"
	b2=$created_id
	net_listen "$(kernel_pod "$b1")"
	pb1=$(pod_ip "$(kernel_pod "$b1")")
	poll_until "the connection inside the isolated network" 30 net_reach "$(kernel_pod "$b2")" "$pb1"
	poll_until "the listener of $b1" 30 net_reach "$(kernel_pod "$b1")" 127.0.0.1
	net_blocked "$(kernel_pod "$a2")" "$pb1" || smoke_fail "an isolated network accepted the connection of a session outside it"
	kc get networkpolicy "np-$net_i" -n "$namespace" >/dev/null || smoke_fail "the network $net_i has no NetworkPolicy"
	echo "isolation: the members of the isolated network $net_i reach each other, a session outside it does not"

	# A network of the scope project, and a session of another project.
	isolation_network "iso-p-$sfx" project
	net_p=$created_id
	[ "$(jq -r .allowed_scope "$stack_dir/last.json")" = project ] || smoke_fail "the network $net_p has the scope '$(jq -r .allowed_scope "$stack_dir/last.json")', want project"
	isolation_session "iso-c1-$sfx" "$net_p"
	c1=$created_id
	isolation_session "iso-x-$sfx" "" "$other"
	x=$created_id
	net_listen "$(kernel_pod "$c1")"
	pc1=$(pod_ip "$(kernel_pod "$c1")")
	poll_until "the connection of a kernel of the same project" 30 net_reach "$(kernel_pod "$a2")" "$pc1"
	poll_until "the listener of $c1" 30 net_reach "$(kernel_pod "$c1")" 127.0.0.1
	poll_until "the connection of a kernel of another network of the same project" 30 net_reach "$(kernel_pod "$b2")" "$pc1"
	poll_until "the listener of $c1" 30 net_reach "$(kernel_pod "$c1")" 127.0.0.1
	net_blocked "$(kernel_pod "$x")" "$pc1" || smoke_fail "a network of the scope project accepted the connection of a kernel of another project"
	echo "isolation: the network $net_p of the scope project accepts the kernels of its project and not those of another project"

	# The scope changes.
	got=$(call_api "$token" PATCH "/networks/$net_p" 200 '{"allowed_scope":"isolated"}' | jq -r .allowed_scope) || smoke_fail "change the scope"
	[ "$got" = isolated ] || smoke_fail "the update answers the scope '$got', want isolated"
	poll_until "the connection of the same project to be refused after the scope became isolated" 60 net_blocked "$(kernel_pod "$a2")" "$pc1"
	call_api "$token" PATCH "/networks/$net_p" 200 '{"allowed_scope":"project"}' >/dev/null || smoke_fail "change the scope back"
	poll_until "the connection of the same project after the scope became project" 60 net_reach "$(kernel_pod "$a2")" "$pc1"
	call_api "$token" POST /networks 400 "$(jq -n --arg p "$BAI_LOCAL_PROJECT_ID" '{project_id: $p, name: "bad-scope", allowed_scope: "everyone"}')" >/dev/null || smoke_fail "the api accepted a scope it does not know"
	call_api "$token" PATCH "/networks/$net_p" 400 '{"allowed_scope":"everyone"}' >/dev/null || smoke_fail "the api accepted an update to a scope it does not know"
	echo "isolation: the scope of $net_p changed to isolated and back, a scope the api does not know is a 400"

	# A session of two kernels, which keeps its kernels connected through the switch of the isolation.
	cs=$(call_api "$token" POST /sessions 201 "$(session_body "iso-cs-$sfx" "" | jq '.cluster_size = 2')" | id_of) || smoke_fail "create the session of two kernels"
	smoke_sessions="$smoke_sessions $cs"
	poll_until "the session of two kernels to be running" 120 state_is "/sessions/$cs" running
	cp1=$(kc get pods -n "$namespace" -l "backend.ai/session-id=$cs" -o jsonpath='{.items[0].metadata.name}')
	cp2=$(kc get pods -n "$namespace" -l "backend.ai/session-id=$cs" -o jsonpath='{.items[1].metadata.name}')
	net_listen "$cp1"
	cip=$(pod_ip "$cp1")
	poll_until "the kernels of the session of two kernels to connect" 30 net_reach "$cp2" "$cip"
	poll_until "the session policy of $cs" 30 kc get networkpolicy "ss-$cs" -n "$namespace"
	echo "isolation: the two kernels of the session $cs connect and the session has its NetworkPolicy"

	# The isolation of the execution environment is switched off and on.
	env_id=$(sql -c "SELECT id FROM execution_environments WHERE name = 'local'")
	[ "$(call_api "$token" GET "/execution-environments/$env_id" 200 | jq -r .network_isolation)" = true ] || smoke_fail "the execution environment has no network isolation by default"
	call_api "$token" PATCH "/execution-environments/$env_id" 400 '{"gateway_namespace":"Bad.Namespace"}' >/dev/null || smoke_fail "the api accepted a gateway namespace that is not a namespace name"
	smoke_isolation_off=$env_id
	call_api "$token" PATCH "/execution-environments/$env_id" 200 '{"network_isolation":false}' >/dev/null || smoke_fail "switch the isolation off"
	poll_until "the NetworkPolicies to be deleted" 90 policies_gone
	poll_until "the connection of a session without a network with the isolation off" 60 net_reach "$(kernel_pod "$a2")" "$pa1"
	echo "isolation: with the isolation off the NetworkPolicies are deleted and the sessions reach each other"
	call_api "$token" PATCH "/execution-environments/$env_id" 200 '{"network_isolation":true}' >/dev/null || smoke_fail "switch the isolation on"
	smoke_isolation_off=
	poll_until "the NetworkPolicies to be made again" 90 policy_count_is 8
	poll_until "the session policy of $cs to be made again" 60 kc get networkpolicy "ss-$cs" -n "$namespace"
	poll_until "the kernels of the session of two kernels to connect after the isolation is on again" 30 net_reach "$cp2" "$cip"
	poll_until "the connection of a session without a network to be refused again" 60 net_blocked "$(kernel_pod "$a2")" "$pa1"
	echo "isolation: with the isolation on again the NetworkPolicies are made again and the sessions are isolated"

	for id in $a1 $a2 $b1 $b2 $c1 $x $cs; do
		call_api "$token" POST "/sessions/$id/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the session $id"
	done
	for id in $a1 $a2 $b1 $b2 $c1 $x $cs; do
		poll_until "the session $id to be terminated" 90 state_is "/sessions/$id" terminated
		smoke_sessions=${smoke_sessions/ $id/}
	done
	project_membership "$other" leave >/dev/null || smoke_fail "leave the other project"
	smoke_joined_projects=${smoke_joined_projects/ $other/}
	for id in $net_i $net_p; do
		call_api "$token" POST "/networks/$id/purge" 202 >/dev/null || smoke_fail "purge the network $id"
		poll_until "the network $id and its objects to be gone" 90 network_gone "$id"
		smoke_networks=${smoke_networks/ $id/}
	done
	echo "isolation: the sessions are terminated and the networks purged with their NetworkPolicies"
}

# policies_gone succeeds when the namespace has no NetworkPolicy.
policies_gone() {
	[ -z "$(kc get networkpolicy -n "$namespace" -o name)" ]
}

# policy_count_is succeeds when the namespace has that many NetworkPolicies.
policy_count_is() {
	[ "$(kc get networkpolicy -n "$namespace" -o name | wc -l | tr -d ' ')" = "$1" ]
}

# to_bytes prints a Kubernetes quantity of memory (a number, or a number with Ki, Mi or Gi) in bytes.
to_bytes() {
	case $1 in
	*Ki) echo $((${1%Ki} * 1024)) ;;
	*Mi) echo $((${1%Mi} * 1024 * 1024)) ;;
	*Gi) echo $((${1%Gi} * 1024 * 1024 * 1024)) ;;
	*) echo "$1" ;;
	esac
}

# device_memory prints the memory of the first device of the ResourceSlices of the fake GPU driver.
device_memory() {
	kc get resourceslices -o json | jq -er --arg d "$gpu_driver" '[.items[] | select(.spec.driver == $d) | .spec.devices[].capacity.memory.value][0]'
}

# smoke_gpu_session runs a session that asks for the slot on the fake DRA device of the cluster and
# checks the ResourceClaim of its kernel Pod: the claim named devices, one request of one device
# that asks the memory, allocated by the driver gpu.example.com, which the execution environment names.
smoke_gpu_session() {
	local name=$1 slot=$2 quantity=$3 memory=$4 session pod claim json driver got request
	session=$(call_api "$token" POST /sessions 201 "$(session_body "$name" "" "$slot" "$quantity")" | id_of) || smoke_fail "create the $slot session"
	smoke_sessions="$smoke_sessions $session"
	poll_until "the $slot session to be running" 90 state_is "/sessions/$session" running
	echo "session $session ($slot=$quantity): running"
	pod=$(kernel_pod "$session")
	claim=$(kc get pod "$pod" -n "$namespace" -o json | jq -r '.spec.resourceClaims[] | select(.name == "devices") | .resourceClaimName')
	[ -n "$claim" ] || smoke_fail "the Pod $pod has no ResourceClaim named devices"
	json=$(kc get resourceclaim "$claim" -n "$namespace" -o json)
	request=cuda-mem
	got=$(jq -r --arg r "$request" '.spec.devices.requests[] | select(.name == $r) | .exactly.count // ""' <<<"$json")
	[ "$got" = 1 ] || smoke_fail "the request $request of the claim $claim asks $got devices, want 1"
	driver=$(jq -r --arg r "$request" '.status.allocation.devices.results[] | select(.request == $r) | .driver' <<<"$json")
	[ "$driver" = "$gpu_driver" ] || smoke_fail "the claim $claim is allocated by the driver '$driver', want $gpu_driver"
	got=$(jq -r --arg r "$request" '.spec.devices.requests[] | select(.name == $r) | .exactly.capacity.requests.memory // ""' <<<"$json")
	[ "$(to_bytes "$got")" = "$memory" ] || smoke_fail "the claim $claim asks the memory '$got', want $memory bytes"
	echo "claim $claim: driver $driver, memory $got"
	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the $slot session"
	poll_until "the $slot session to be terminated" 90 state_is "/sessions/$session" terminated
	smoke_sessions=${smoke_sessions/ $session/}
	echo "session $session: terminated"
}

# kernel_ids prints the ids of the kernels of a session.
kernel_ids() {
	curl_api "$token" POST "/sessions/$1/kernels/search" '{}' >/dev/null
	jq -r '.items[].id' "$stack_dir/last.json"
}

# left_of prints what the cluster still holds of a session and its kernels: the Pods, the Jobs, the
# claims, the PodGroup and the environ Secrets. It prints nothing when everything is gone, and a line
# for a lookup that failed.
left_of() {
	local session=$1 kernel groups
	shift
	kc get pods,jobs,resourceclaims,podgroups -n "$namespace" -l "backend.ai/session-id=$session" -o name 2>/dev/null || echo "lookup failed"
	groups=$(kc get podgroups -n "$namespace" -o name 2>/dev/null) || echo "lookup failed"
	grep -F "/$session" <<<"$groups" || true
	for kernel in "$@"; do
		kc get secret "env-$kernel" -n "$namespace" --ignore-not-found -o name 2>/dev/null || echo "lookup failed"
	done
}

nothing_left_of() {
	[ -z "$(left_of "$@")" ]
}

# smoke_resource_group runs a session of the resource group and checks that its Pod runs on a node
# whose node label has the value the group selects.
smoke_resource_group() {
	local name=$1 group=$2 value=$3 session pod node got
	session=$(call_api "$token" POST /sessions 201 "$(session_body "$name" "" | jq --arg g "$group" '.resource_group_id = $g')" | id_of) || smoke_fail "create the session of the resource group of $value"
	smoke_sessions="$smoke_sessions $session"
	poll_until "the session of the resource group of $value to be running" 90 state_is "/sessions/$session" running
	pod=$(kernel_pod "$session")
	node=$(kc get pod "$pod" -n "$namespace" -o jsonpath='{.spec.nodeName}')
	got=$(kc get node "$node" -o json | jq -r '.metadata.labels["backend.ai/node-pool"]')
	[ "$got" = "$value" ] || smoke_fail "the Pod $pod of the resource group of $value runs on the node $node of the value '$got'"
	echo "session $session: resource group $group, Pod $pod on the node $node (backend.ai/node-pool=$got)"
	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the session of the resource group of $value"
	poll_until "the session of the resource group of $value to be terminated" 90 state_is "/sessions/$session" terminated
	smoke_sessions=${smoke_sessions/ $session/}
}

# smoke_batch runs a batch session whose command runs a few seconds and exits with the code. It
# checks that the Job is made, that the session ends with the exit code and the matching result,
# that the Job makes one Pod and no retry, and that after the end the Job, the Pod, the claim and
# the environ Secret are gone.
smoke_batch() {
	local name=$1 code=$2 session kernel result created
	local body
	body=$(session_body "$name" "" | jq --arg c "sleep 5; exit $code" '. + {session_type: "batch", batch: {startup_command: $c}}')
	session=$(call_api "$token" POST /sessions 201 "$body" | id_of) || smoke_fail "create the batch session"
	smoke_sessions="$smoke_sessions $session"
	kernel=$(kernel_ids "$session")
	[ -n "$kernel" ] || smoke_fail "the batch session $session has no kernel"
	poll_until "the Job of the batch session" 90 kc get job "$kernel" -n "$namespace"
	echo "batch session $session: Job $kernel"
	poll_until "the batch session to be terminated" 90 state_is "/sessions/$session" terminated
	smoke_sessions=${smoke_sessions/ $session/}
	curl_api "$token" POST "/sessions/$session/kernels/search" '{}' >/dev/null
	got=$(jq -r '.items[0].exit_code' "$stack_dir/last.json")
	[ "$got" = "$code" ] || smoke_fail "the batch session $session ended with the exit code $got, want $code"
	result=success
	[ "$code" = 0 ] || result=failure
	curl_api "$token" GET "/sessions/$session" >/dev/null
	[ "$(jq -r .result "$stack_dir/last.json")" = "$result" ] || smoke_fail "the batch session $session has the result $(jq -r .result "$stack_dir/last.json"), want $result"
	created=$(kc get events -n "$namespace" --field-selector "involvedObject.name=$kernel,reason=SuccessfulCreate" -o json | jq '.items | length')
	[ "$created" = 1 ] || smoke_fail "the Job $kernel made $created Pods, want 1 (no retry)"
	# The Pod of a kernel that ended on its own stays for the release grace of the worker (1 minute).
	poll_until "the Job, the Pod, the claim and the Secret of $session to be gone" 150 nothing_left_of "$session" "$kernel"
	echo "batch session $session: exit code $code, result $result, one Pod, nothing left"
}

# --- smoke: the logs of sessions ---

# The limit of a page of the paging check, far below the 250 lines of its session.
log_page=17

# batch_session creates a batch session of the command ($2), with the bootstrap script ($3, none when
# empty) and the slot ($4, none when empty) with the quantity ($5), and sets created_id.
batch_session() {
	local name=$1 command=$2 bootstrap=${3:-} slot=${4:-} quantity=${5:-} body id
	body=$(session_body "$name" "" "$slot" "$quantity" | jq --arg c "$command" --arg b "$bootstrap" \
		'. + {session_type: "batch", batch: {startup_command: $c}} + (if $b == "" then {} else {bootstrap_script: $b} end)')
	id=$(call_api "$token" POST /sessions 201 "$body" | id_of) || smoke_fail "create the batch session $name"
	smoke_sessions="$smoke_sessions $id"
	created_id=$id
}

# end_batch waits until the batch session ($1) ends successfully on its own.
end_batch() {
	poll_until "the batch session $1 to be terminated" 90 state_is "/sessions/$1" terminated
	smoke_sessions=${smoke_sessions/ $1/}
	curl_api "$token" GET "/sessions/$1" >/dev/null
	[ "$(jq -r .result "$stack_dir/last.json")" = success ] || smoke_fail "the batch session $1 has the result $(jq -r .result "$stack_dir/last.json"), want success"
}

# gql_call sends a GraphQL request with the token ($1), the query ($2) and the variables ($3), keeps
# the body in $stack_dir/last.json and prints it.
gql_call() {
	local body
	body=$(jq -n --arg q "$2" --argjson v "$3" '{query: $q, variables: $v}')
	curl -sS --connect-timeout 5 --max-time 30 -o "$stack_dir/last.json" -H "Authorization: Bearer $1" \
		-H 'Content-Type: application/json' --data "$body" "$gql_api" || return 1
	cat "$stack_dir/last.json"
}

# shellcheck disable=SC2016 # the variables are those of GraphQL
log_query='query($scope: SessionLogScope!, $stream: SessionLogStream, $contains: String, $order: SessionLogOrder, $first: Int, $after: String) {
  scopedSessionLogConnection(scope: $scope, stream: $stream, contains: $contains, order: $order, first: $first, after: $after) {
    edges { cursor node { sessionId kernelId stream time body } }
    pageInfo { hasNextPage }
  }
}'

# log_page_of reads one page of the session logs with the API ($1: rest or gql), the token ($2), the
# scope of REST ($3, such as {"session_id":"..."}) and the conditions ($4: stream, contains, order,
# limit and after). It prints {lines: [{session_id, kernel_id, stream, time, body, cursor}], more}.
log_page_of() {
	local kind=$1 token_=$2 scope=$3 cond=$4 out
	if [ "$kind" = rest ]; then
		out=$(call_api "$token_" POST /session-logs/scoped/search/cursor 200 "$(jq -n --argjson s "$scope" --argjson c "$cond" '{scope: $s} + $c')") || return 1
		jq -c '{lines: [.edges[] | .node + {cursor}], more: .page_info.has_next_page}' <<<"$out"
		return
	fi
	out=$(gql_call "$token_" "$log_query" "$(jq -n --argjson s "$scope" --argjson c "$cond" '
		{scope: ($s | with_entries(.key |= sub("_id$"; "Id"))), contains: $c.contains, after: $c.after, first: $c.limit,
		 stream: ($c.stream | if . then ascii_upcase else null end), order: ($c.order | if . then ascii_upcase else null end)}
		| with_entries(select(.value != null))')") || return 1
	if jq -e '.errors' >/dev/null <<<"$out"; then
		echo "GraphQL: $out" >&2
		return 1
	fi
	jq -c '.data.scopedSessionLogConnection | {lines: [.edges[] | {session_id: .node.sessionId, kernel_id: .node.kernelId,
		stream: (.node.stream | ascii_downcase), time: .node.time, body: .node.body, cursor}], more: .pageInfo.hasNextPage}' <<<"$out"
}

# log_lines reads every page of log_page_of, with the same arguments, and prints the lines as
# [[session_id, kernel_id, stream, time, body]].
log_lines() {
	local kind=$1 token_=$2 scope=$3 cond=$4 page all='[]' after=
	while :; do
		page=$(log_page_of "$kind" "$token_" "$scope" "$(jq -c --arg a "$after" '. + (if $a == "" then {} else {after: $a} end)' <<<"$cond")") || return 1
		all=$(jq -c --argjson p "$page" '. + [$p.lines[] | [.session_id, .kernel_id, .stream, .time, .body]]' <<<"$all")
		[ "$(jq -r .more <<<"$page")" = true ] || break
		after=$(jq -er '.lines[-1].cursor' <<<"$page") || return 1
	done
	printf '%s\n' "$all"
}

# same_lines reads the lines through REST and GraphQL, with the same arguments as log_page_of without
# the API, checks that the two are the same and sets read_lines.
read_lines=
same_lines() {
	local rest gql
	rest=$(log_lines rest "$@") || smoke_fail "read the session logs through REST"
	gql=$(log_lines gql "$@") || smoke_fail "read the session logs through GraphQL"
	[ "$rest" = "$gql" ] || smoke_fail "REST and GraphQL differ: $(head -c 600 <<<"$rest") / $(head -c 600 <<<"$gql")"
	read_lines=$rest
}

# bodies prints the bodies of the stream ($2) of read_lines ($1) as a JSON array.
bodies() {
	jq -c --arg s "$2" '[.[] | select(.[2] == $s) | .[4]]' <<<"$1"
}

# log_status prints the status of the REST query of the session logs of the scope ($2) with the token ($1).
log_status() {
	curl_api "$1" POST /session-logs/scoped/search/cursor "$(jq -n --argjson s "$2" '{scope: $s}')"
}

# smoke_session_logs checks the logs of ended sessions. Args: the suffix of the run.
smoke_session_logs() {
	local sfx=$1 viewer_token one mixed long next one_kernel mixed_kernel long_kernel pod claim node next_pod next_claim from ended took
	local scope_one scope_mixed scope_long line out err want long_line injected share lines order i expected got reversed
	echo "session logs:"
	# A stack made before `up` added the viewer has neither.
	[ -s "$stack_dir/viewer.token" ] && [ -n "${BAI_LOCAL_VIEWER_ID:-}" ] || smoke_fail "the stack has no viewer user: run down and up"
	viewer_token=$(cat "$stack_dir/viewer.token")

	line=one-line-$sfx
	# The session of one line holds the whole device of the fake GPU.
	batch_session "log-one-$sfx" "echo $line" "" cuda.device 1
	one=$created_id
	injected="{\"backendai_user_id\":\"$BAI_LOCAL_VIEWER_ID\",\"backendai_session_id\":\"$one\"}"
	long_line="long-$sfx-$(printf '%040000d' 0 | tr 0 x)-end"
	# The first line of the bootstrap script and of the command are written before the kernel is ready.
	# The long line comes last: the parts of a line over 16KB are mixed when the other stream writes.
	batch_session "log-mixed-$sfx" "echo first-$sfx
echo err-$sfx >&2
echo
printf '%s\\n' '한글 로그 \"quote\" \\back \$dollar \`tick\` <>&| 100% ✓'
printf 'tab\\there-$sfx\\n'
echo '$injected'
printf 'long-$sfx-'; head -c 40000 /dev/zero | tr '\\0' x; echo -end" "echo boot-$sfx"
	mixed=$created_id
	batch_session "log-long-$sfx" "i=1; while [ \$i -le 250 ]; do echo page-$sfx-\$i; i=\$((i+1)); done"
	long=$created_id
	echo "batch sessions: one line $one, text $mixed, 250 lines $long"

	end_batch "$one"
	ended=$SECONDS
	one_kernel=$(kernel_ids "$one")
	pod=$(kernel_pod "$one" 2>/dev/null || true)
	[ -n "$pod" ] || smoke_fail "the Pod of $one is gone right after its end: the release grace did not apply"
	node=$(kc get pod "$pod" -n "$namespace" -o jsonpath='{.spec.nodeName}')
	claim=$(kc get pod "$pod" -n "$namespace" -o json | jq -r '.spec.resourceClaims[] | select(.name == "devices") | .resourceClaimName')
	out=$(kc get resourceclaim "$claim" -n "$namespace" -o json)
	echo "  ended: Pod $pod ($(kc get pod "$pod" -n "$namespace" -o jsonpath='{.status.phase}')) stays on $node, claim $claim allocated=$(jq -r '.status.allocation != null' <<<"$out") reservedFor=$(jq -c '.status.reservedFor // []' <<<"$out")"

	# The next session asks for the same device while the Pod of the ended kernel is there.
	from=$SECONDS
	next=$(call_api "$token" POST /sessions 201 "$(session_body "log-next-$sfx" "" cuda.device 1)" | id_of) || smoke_fail "create the next GPU session"
	smoke_sessions="$smoke_sessions $next"
	poll_until "the next session of the device to be running while the ended kernel holds its Pod" 40 state_is "/sessions/$next" running
	[ -n "$(kernel_pod "$one" 2>/dev/null || true)" ] || smoke_fail "the Pod of $one was gone before the next session ran: the check is not conclusive"
	next_pod=$(kernel_pod "$next")
	[ "$(kc get pod "$next_pod" -n "$namespace" -o jsonpath='{.spec.nodeName}')" = "$node" ] || smoke_fail "the next session runs on another node than $node"
	next_claim=$(kc get pod "$next_pod" -n "$namespace" -o json | jq -r '.spec.resourceClaims[] | select(.name == "devices") | .resourceClaimName')
	echo "  the next session of the whole device runs after $((SECONDS - from))s while $pod is there: claim $next_claim $(kc get resourceclaim "$next_claim" -n "$namespace" -o json | jq -c '[.status.allocation.devices.results[] | {driver, device}]')"
	call_api "$token" POST "/sessions/$next/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the next GPU session"
	poll_until "the next GPU session to be terminated" 90 state_is "/sessions/$next" terminated
	smoke_sessions=${smoke_sessions/ $next/}

	end_batch "$mixed"
	end_batch "$long"
	mixed_kernel=$(kernel_ids "$mixed")
	long_kernel=$(kernel_ids "$long")
	poll_until "the Pod and the claim of $one to be gone" 150 nothing_left_of "$one" "$one_kernel"
	took=$((SECONDS - ended))
	[ "$took" -ge 50 ] || smoke_fail "the Pod of $one was gone ${took}s after its end, before the release grace"
	echo "  the Pod of $one is deleted ${took}s after its end"
	poll_until "the Pods of $mixed to be gone" 150 nothing_left_of "$mixed" "$mixed_kernel"
	poll_until "the Pods of $long to be gone" 150 nothing_left_of "$long" "$long_kernel"

	echo "1. the line of a session of one line, after its Pod is deleted"
	scope_one="{\"session_id\":\"$one\"}"
	same_lines "$token" "$scope_one" '{}'
	[ "$(bodies "$read_lines" stdout)" = "$(jq -nc --arg l "$line" '[$l]')" ] || smoke_fail "the stdout of $one is $(bodies "$read_lines" stdout)"
	jq -e --arg s "$one" --arg k "$one_kernel" 'all(.[]; .[0] == $s and .[1] == $k and .[3] != null)' <<<"$read_lines" >/dev/null ||
		smoke_fail "a line of $one has another session or kernel, or no time: $read_lines"
	echo "  REST and GraphQL: $(jq -c --arg l "$line" '.[] | select(.[4] == $l)' <<<"$read_lines")"

	echo "2. a plain user with no read of the session is refused, and reads it after a share"
	got=$(log_status "$viewer_token" "$scope_one")
	[ "$got" = 403 ] || smoke_fail "the REST query of the viewer got $got, want 403: $(cat "$stack_dir/last.json")"
	echo "  REST: 403 $(jq -c '{title, detail}' "$stack_dir/last.json")"
	out=$(gql_call "$viewer_token" "$log_query" "{\"scope\":{\"sessionId\":\"$one\"}}")
	jq -e '.errors and (.data == null or .data.scopedSessionLogConnection == null)' <<<"$out" >/dev/null || smoke_fail "the GraphQL query of the viewer is not refused: $out"
	got=$(jq -r '.errors[0].extensions.code // ""' <<<"$out")
	[ "$got" = session_read_forbidden ] || smoke_fail "the GraphQL query of the viewer is refused with the code '$got', want session_read_forbidden: $out"
	echo "  GraphQL: $(jq -c '.errors[0] | {message, extensions}' <<<"$out")"
	share=$(call_api "$token" POST /entity-shares 201 "$(jq -n --arg t "$one" --arg u "$BAI_LOCAL_VIEWER_ID" \
		'{target_entity_type: "session", target_entity_id: $t, recipient: {user_id: $u}, permissions: ["read"]}')" | id_of) || smoke_fail "share the session"
	call_api "$viewer_token" POST "/entity-shares/$share/accept" 200 >/dev/null || smoke_fail "accept the share"
	same_lines "$viewer_token" "$scope_one" '{}'
	[ "$(bodies "$read_lines" stdout)" = "$(jq -nc --arg l "$line" '[$l]')" ] || smoke_fail "the viewer reads $(bodies "$read_lines" stdout) after the share"
	echo "  after the share $share of read: $(bodies "$read_lines" stdout)"

	echo "3. the lines as they were written, both streams"
	scope_mixed="{\"session_id\":\"$mixed\"}"
	same_lines "$token" "$scope_mixed" '{}'
	want=$(jq -nc --arg b "boot-$sfx" --arg f "first-$sfx" --arg k '한글 로그 "quote" \back $dollar `tick` <>&| 100% ✓' \
		--arg t "$(printf 'tab\there-%s' "$sfx")" --arg j "$injected" --arg l "$long_line" '[$b, $f, "", $k, $t, $j, $l]')
	out=$(bodies "$read_lines" stdout)
	[ "$out" = "$want" ] || smoke_fail "the stdout of $mixed differs: $(jq -c 'map(if length > 100 then .[:60] + "..(\(length))" else . end)' <<<"$out")"
	echo "  stdout: $(jq -c 'map(if length > 100 then .[:20] + "..(\(length) characters)" else . end)' <<<"$out")"
	err=$(bodies "$read_lines" stderr)
	jq -e --arg e "err-$sfx" --arg f "first-$sfx" '(index($e) != null) and (index($f) == null)' <<<"$err" >/dev/null || smoke_fail "the stderr of $mixed is $err"
	jq -e --arg s "$mixed" --arg k "$mixed_kernel" 'all(.[]; .[0] == $s and .[1] == $k)' <<<"$read_lines" >/dev/null || smoke_fail "a line of $mixed has another session or kernel"
	echo "  stderr: $err"
	for i in stdout stderr; do
		same_lines "$token" "$scope_mixed" "{\"stream\":\"$i\"}"
		jq -e --arg s "$i" 'length > 0 and all(.[]; .[2] == $s)' <<<"$read_lines" >/dev/null || smoke_fail "the stream condition $i gave other lines"
	done
	echo "  the stream condition gives the lines of one stream"
	same_lines "$token" "$scope_one" '{}'
	jq -e --arg j "$injected" 'all(.[]; .[4] != $j)' <<<"$read_lines" >/dev/null || smoke_fail "the line with the ids of $one is in the logs of $one"
	same_lines "$token" "{\"user_id\":\"$BAI_LOCAL_VIEWER_ID\"}" '{}'
	[ "$read_lines" = '[]' ] || smoke_fail "the lines with the user id of the viewer are in the logs of the viewer: $read_lines"
	same_lines "$token" "{\"user_id\":\"$BAI_LOCAL_USER_ID\"}" "$(jq -nc --arg c "$injected" '{contains: $c}')"
	jq -e --arg j "$injected" --arg s "$mixed" 'any(.[]; .[0] == $s and .[4] == $j)' <<<"$read_lines" >/dev/null ||
		smoke_fail "the user id scope of the owner does not read the line with the ids of the viewer: $read_lines"
	echo "  the line $injected stays in the session that wrote it: the owner reads it by the user id, the viewer reads nothing"

	echo "4. pages of $log_page lines in both orders"
	scope_long="{\"session_id\":\"$long\"}"
	expected=$(jq -nc --arg p "page-$sfx-" '[range(1; 251) | $p + tostring]')
	reversed=$(jq -c reverse <<<"$expected")
	for order in oldest_first newest_first; do
		same_lines "$token" "$scope_long" "{\"contains\":\"page-$sfx-\",\"order\":\"$order\",\"limit\":$log_page}"
		lines=$(jq -c '[.[] | .[4]]' <<<"$read_lines")
		want=$expected
		[ "$order" = oldest_first ] || want=$reversed
		[ "$lines" = "$want" ] || smoke_fail "$order: $(jq length <<<"$lines") lines, missing $(jq -c --argjson w "$want" '$w - . | length' <<<"$lines"), repeated $(jq -c 'length - (unique | length)' <<<"$lines")"
		echo "  $order: 250 lines by pages of $log_page, none missing or repeated, in order, the same through REST and GraphQL"
	done

	echo "5. the output before the kernel was ready is in the default query"
	same_lines "$token" "$scope_mixed" '{}'
	jq -e --arg b "boot-$sfx" --arg f "first-$sfx" '[.[] | .[4]] | index($b) != null and index($f) != null' <<<"$read_lines" >/dev/null ||
		smoke_fail "the first lines of the bootstrap script and of the command are not read"
	echo "  boot-$sfx (bootstrap script) and first-$sfx (command) are read"
	echo "session logs: ok"
}

# --- smoke: the metrics of sessions ---

# The memory a session of session_body asks, its limit.
session_mem=67108864

# shellcheck disable=SC2016 # the variables are those of GraphQL
metric_query='query($scope: SessionMetricScope!, $input: SessionMetricQueryInput!) {
  scopedSessionMetric(scope: $scope, input: $input) { result { metric { key value } values { value } } }
}'

# session_metrics prints the utilization series of the scope ($1, such as {"sessionId":"..."}) as
# [{<label>: ..., value: <number>}].
session_metrics() {
	local out
	out=$(gql_call "$token" "$metric_query" "$(jq -n --argjson s "$1" '{scope: $s, input: {query: "backendai_container_utilization"}}')") || return 1
	if jq -e '.errors' >/dev/null <<<"$out"; then
		echo "GraphQL: $out" >&2
		return 1
	fi
	jq -c '[.data.scopedSessionMetric.result[] | (.metric | from_entries) + {value: (.values[-1].value | tonumber)}]' <<<"$out"
}

# metrics_ready succeeds when the session ($1) has the six series of CPU and memory, each once, and
# uses CPU (more than 10 millicores); it keeps them in read_metrics.
read_metrics=
metrics_ready() {
	read_metrics=$(session_metrics "{\"sessionId\":\"$1\"}") || return 1
	jq -e '[.[] | select(.container_metric_name == "cpu_util" or .container_metric_name == "mem")] | length == 6 and ([.[] | .container_metric_name + "/" + .value_type] | unique | length) == 6
		and any(.[]; .container_metric_name == "cpu_util" and .value_type == "current" and .value > 10)' <<<"$read_metrics" >/dev/null
}

# metric_value prints the current value of the metric ($2) of the session ($1), and fails when the
# session has none.
metric_value() {
	session_metrics "{\"sessionId\":\"$1\"}" | jq -e --arg m "$2" '.[] | select(.container_metric_name == $m and .value_type == "current") | .value'
}

# metric_above succeeds when the session ($1) has one current value of the metric ($2) and it is
# more than the bound ($3).
metric_above() {
	local value
	value=$(metric_value "$1" "$2") || return 1
	jq -en --argjson v "$value" --argjson b "$3" '$v > $b' >/dev/null
}

# node_agent prints the agent id label of the node of the Pod ($1).
node_agent() {
	local node
	node=$(kc get pod "$1" -n "$namespace" -o jsonpath='{.spec.nodeName}') || return 1
	kc get node "$node" -o jsonpath='{.metadata.labels.backend\.ai/agent-id}'
}

# send_traffic makes the kernel of the session ($2) send to that of the session ($1) until they end.
send_traffic() {
	local ip
	ip=$(pod_ip "$(kernel_pod "$1")") || return 1
	# dd discards what the connection gives and sends nothing back; the loop listens again when it ends.
	kc --request-timeout=30s exec -n "$namespace" "$(kernel_pod "$1")" -c kernel -- sh -c 'nohup sh -c "while true; do nc -l -p 9000 -e dd of=/dev/null; done" >/dev/null 2>&1 &' || return 1
	kc --request-timeout=30s exec -n "$namespace" "$(kernel_pod "$2")" -c kernel -- sh -c "nohup sh -c 'while true; do nc -w 3 $ip 9000 </dev/zero >/dev/null; sleep 1; done' >/dev/null 2>&1 &"
}

# scope_sessions_are waits until the series of the scope ($1) hold each session of $2 and none of
# $3 (ids separated by a space), then checks that every session of them has the value ($5) in the
# column ($4) of sessions; no column is checked when $4 is left out.
scope_sessions_are() {
	local scope=$1 in=$2 out=$3 column=${4:-} value=${5:-} got="" id ids other _
	for _ in $(seq 1 120); do
		got=$(session_metrics "$scope" | jq -r '[.[].backendai_session_id] | unique | join(" ")') || got=
		ids=1
		for id in $in; do
			[[ " $got " == *" $id "* ]] || ids=
		done
		[ -z "$ids" ] || break
		sleep 1
	done
	for id in $in; do
		[[ " $got " == *" $id "* ]] || smoke_fail "the scope $scope has no series of the session $id: $got"
	done
	for id in $out; do
		[[ " $got " != *" $id "* ]] || smoke_fail "the scope $scope has series of the session $id of another scope"
	done
	if [ -n "$column" ]; then
		other=$(sql -c "SELECT count(*) FROM sessions WHERE id = ANY(string_to_array('$got', ' ')::uuid[]) AND $column <> '$value'")
		[ "$other" = 0 ] || smoke_fail "the scope $scope has series of $other sessions of another $column: $got"
	fi
	echo "  $scope: the sessions of the scope alone"
}

# kernel_connection prints reached or refused: whether the kernel of the pod ($1) gets an answer
# from the URL ($2). It fails when the command does not run in the kernel.
kernel_connection() {
	# shellcheck disable=SC2016 # $1 is that of the shell in the kernel
	kc --request-timeout=30s exec -n "$namespace" "$1" -c kernel -- \
		sh -c 'if wget -q -T 3 -O /dev/null "$1" 2>/dev/null; then echo reached; else echo refused; fi' sh "$2"
}

# kernel_reaches succeeds when kernel_connection prints reached.
kernel_reaches() {
	[ "$(kernel_connection "$1" "$2")" = reached ]
}

# unmanaged_pod creates a Pod of the name ($1) that Backend.AI did not make: a busy container
# `kernel` with the session id label ($2) alone.
unmanaged_pod() {
	smoke_pods="$smoke_pods $1"
	jq -n --arg n "$1" --arg s "$2" --arg i "$kernel_image" --arg ns "$namespace" '
		{apiVersion: "v1", kind: "Pod", metadata: {name: $n, namespace: $ns, labels: {"backend.ai/session-id": $s}},
		 spec: {automountServiceAccountToken: false, terminationGracePeriodSeconds: 0,
		   containers: [{name: "kernel", image: $i, command: ["sh", "-c", "while :; do :; done"],
		     resources: {limits: {cpu: "100m", memory: "64Mi"}}}]}}' | kc create -f - >/dev/null || smoke_fail "create the unmanaged Pod"
	kc wait --for=condition=Ready "pod/$1" -n "$namespace" --timeout=90s >/dev/null || smoke_fail "the unmanaged Pod is not ready"
}

# shellcheck disable=SC2016 # the variables are those of GraphQL
admin_node_query='query($input: AgentMetricQueryInput!) {
  adminAgentMetric(input: $input) { result { metric { key value } } }
}'

# shellcheck disable=SC2016 # the variables are those of GraphQL
scoped_node_query='query($scope: AgentMetricScope!, $input: AgentMetricQueryInput!) {
  scopedAgentMetric(scope: $scope, input: $input) { result { metric { key value } } }
}'

# node_series_agents prints the agent ids of the series of the metric ($1), sorted and separated by a
# space: of the scope ($2, such as {"resourceGroupId":"..."}), or of the whole system when it is left
# out. A series with no agent id is "none", and with a scope of a resource group a series of another
# group is "other-group".
node_series_agents() {
	local metric=$1 scope=${2:-} query=$admin_node_query field=adminAgentMetric out
	if [ -n "$scope" ]; then
		query=$scoped_node_query
		field=scopedAgentMetric
	fi
	out=$(gql_call "$token" "$query" "$(jq -n --arg q "$metric" --argjson s "${scope:-null}" '{input: {query: $q}} + (if $s == null then {} else {scope: $s} end)')") || return 1
	if jq -e '.errors' >/dev/null <<<"$out"; then
		echo "GraphQL: $out" >&2
		return 1
	fi
	jq -r --arg f "$field" --argjson s "${scope:-null}" '[.data[$f].result[] | (.metric | from_entries)
		| if $s.resourceGroupId != null and .backendai_resource_group_id != $s.resourceGroupId then "other-group"
		  else .backendai_agent_id // "none" end] | unique | join(" ")' <<<"$out"
}

# node_agents_are succeeds when node_series_agents of the metric ($1) and the scope ($3) prints $2;
# it keeps what it printed in read_agents.
read_agents=
node_agents_are() {
	read_agents=$(node_series_agents "$1" "${3:-}") || return 1
	[ "$read_agents" = "$2" ]
}

# wait_node_agents waits until node_agents_are, and fails with what it read last. Args as there.
wait_node_agents() {
	local _
	for _ in $(seq 1 120); do
		if node_agents_are "$@"; then
			return 0
		fi
		sleep 1
	done
	smoke_fail "the agents of $1 of the scope '${3:-all}' are '$read_agents', want '$2'"
}

# otlp_metric is the metric smoke_otlp_metrics sends; the store keeps its name after the run.
otlp_metric=bai_smoke_otlp

# smoke_otlp_metrics sends metrics over OTLP/HTTP from the kernel of the Pod ($1) that claim to be
# of another session ($2), and checks that they are stored with the ids of the Pod. Args also: the
# agent id of the node of the Pod and the suffix of the run.
smoke_otlp_metrics() {
	local pod=$1 other=$2 agent=$3 run=$4 service body labels match want got policy
	policy=$(kc get service otel-collector-otlp -n bai-logs -o jsonpath='{.spec.internalTrafficPolicy}') || smoke_fail "read the Service otel-collector-otlp"
	[ "$policy" = Local ] || smoke_fail "the Service otel-collector-otlp has the internalTrafficPolicy '$policy', want Local"
	service=$(kc get service otel-collector-otlp -n bai-logs -o jsonpath='{.spec.clusterIP}')
	body=$(jq -nc --arg s "$other" --arg m "$otlp_metric" --arg r "$run" --arg t "$(date +%s)000000000" '
		def attrs: to_entries | map({key: .key, value: {stringValue: .value}});
		{"backendai_session_id": $s, "backendai.session.id": $s, "backendai-session-id": $s} as $claims |
		{resourceMetrics: [{resource: {attributes: ($claims | attrs)}, scopeMetrics: [{metrics: [
			($m, "backendai_container_utilization") | {name: ., gauge: {dataPoints: [
				{timeUnixNano: $t, asDouble: 1, attributes: ($claims + {run: $r} | attrs)}]}}]}]}]}')
	# shellcheck disable=SC2016 # $1 and $2 are those of the shell in the kernel
	kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- \
		sh -c 'wget -q -T 5 -O /dev/null --header "Content-Type: application/json" --post-data "$1" "$2"' sh "$body" "http://$service:4318/v1/metrics" ||
		smoke_fail "send metrics over OTLP from the kernel of $pod"
	labels=$(kc get pod "$pod" -n "$namespace" -o json | jq -c .metadata.labels) || smoke_fail "read the labels of $pod"
	want=$(jq -cS --arg m "$otlp_metric" --arg r "$run" --arg a "$agent" '[{__name__: $m, run: $r, backendai_agent_id: $a,
		backendai_domain_id: .["backend.ai/domain-id"], backendai_project_id: .["backend.ai/project-id"],
		backendai_user_id: .["backend.ai/user-id"], backendai_resource_group_id: .["backend.ai/resource-group-id"],
		backendai_deployment_id: (.["backend.ai/deployment-id"] // "undefined"),
		backendai_session_id: .["backend.ai/session-id"], backendai_kernel_id: .["backend.ai/kernel-id"],
		backendai_workload_id: .["backend.ai/session-id"]}]' <<<"$labels")
	# Every series of the run: the one of the reserved name would be among them.
	match="match[]={run=\"$run\"}"
	got='[]'
	for _ in $(seq 1 60); do
		got=$(curl -fsS --max-time 30 "http://127.0.0.1:$metrics_port/api/v1/series" --data-urlencode "$match" | jq -cS .data) || smoke_fail "read the series of VictoriaMetrics"
		[ "$got" = '[]' ] || break
		sleep 1
	done
	[ "$got" = "$want" ] || smoke_fail "the metrics sent over OTLP are stored as $got, want $want"
	echo "  stored with the ids of the sender, no backendai_ metric of the kernel"
}

# smoke_node_metrics checks the metrics of nodes with the sessions of smoke_session_metrics. Args:
# the kernel Pods of the sessions of the two nodes, then the agent ids of those nodes.
smoke_node_metrics() {
	local pod_a=$1 pod_b=$2 agent_a=$3 agent_b=$4 all metric pod got ips service answer policy
	echo "node metrics:"
	# With another policy a Collector reads the node-exporter of any node and stores its values under
	# the agent id of its own node, which the sets of agents below do not show.
	policy=$(kc get service node-exporter -n bai-metrics -o jsonpath='{.spec.internalTrafficPolicy}') || smoke_fail "read the Service node-exporter"
	[ "$policy" = Local ] || smoke_fail "the Service node-exporter has the internalTrafficPolicy '$policy', want Local: a Collector would read the node-exporter of another node"
	all=$(sql -c "SELECT string_agg(id::text, ' ' ORDER BY id::text) FROM agents") || smoke_fail "read the agents"
	[ "$(wc -w <<<"$all")" -eq 2 ] && [[ " $all " == *" $agent_a "* ]] && [[ " $all " == *" $agent_b "* ]] ||
		smoke_fail "the registered agents are '$all', want those of the two nodes, $agent_a and $agent_b"
	for metric in node_cpu_seconds_total node_memory_MemAvailable_bytes; do
		wait_node_agents "$metric" "$all"
		wait_node_agents "$metric" "$agent_a" "{\"resourceGroupId\":\"$BAI_LOCAL_RESOURCE_GROUP_ID\"}"
		wait_node_agents "$metric" "$agent_b" "{\"resourceGroupId\":\"$BAI_LOCAL_RESOURCE_GROUP_B_ID\"}"
		echo "  $metric: every agent, and in each resource group its agent alone"
	done

	# The control, CoreDNS, is reached in smoke_session_metrics from pod_a and here from pod_b.
	got=$(kc get pods -n kube-system -l k8s-app=kube-dns -o jsonpath='{.items[0].status.podIP}')
	poll_until "the kernel of $pod_b to reach $got" 30 kernel_reaches "$pod_b" "http://$got:9153/metrics"
	ips=$(kc get pods -n bai-metrics -l app=node-exporter -o jsonpath='{.items[*].status.podIP}')
	[ "$(wc -w <<<"$ips")" -eq 2 ] || smoke_fail "the addresses of the Pods of node-exporter are '$ips', want two"
	service=$(kc get service node-exporter -n bai-metrics -o jsonpath='{.spec.clusterIP}')
	# From a kernel on each node: to the node-exporter of its node and of the other.
	for pod in "$pod_a" "$pod_b"; do
		for got in $ips $service; do
			answer=$(kernel_connection "$pod" "http://$got:9100/metrics") || smoke_fail "connect from the kernel of $pod to $got"
			[ "$answer" = refused ] || smoke_fail "the kernel of $pod to node-exporter at $got: $answer, want refused"
		done
	done
	echo "  refused at $ips and $service from a kernel of each node"
}

# smoke_session_metrics checks the metrics of sessions. Args: the suffix of the run.
smoke_session_metrics() {
	local sfx=$1 stray stray_id a b c pod limit other domain group_a group_b got url vm_pod vm_service dns_pod dns_service answer net agent_a agent_b written
	echo "session metrics:"
	# The Pod runs before the sessions, so it is scraped by the time their values are there.
	stray=bai-smoke-unmanaged-$sfx
	stray_id=$(uuidgen | tr "[:upper:]" "[:lower:]")
	unmanaged_pod "$stray" "$stray_id"

	domain=$(sql -c "SELECT domain_id FROM projects WHERE id = '$BAI_LOCAL_PROJECT_ID'")
	other=$(call_api "$token" POST /projects 201 "$(jq -n --arg d "$domain" --arg n "metrics-$sfx" '{domain_id: $d, name: $n}')" | id_of) || smoke_fail "create the other project"
	# Join before the link, as in smoke_isolation.
	project_membership "$other" join >/dev/null || smoke_fail "join the other project"
	smoke_joined_projects="$smoke_joined_projects $other"
	group_a=$BAI_LOCAL_RESOURCE_GROUP_ID
	group_b=$BAI_LOCAL_RESOURCE_GROUP_B_ID
	call_api "$token" POST /project-resource-groups/link 200 "$(jq -n --arg p "$other" --arg g "$group_a" '{project_id: $p, resource_group_id: $g}')" >/dev/null || smoke_fail "link the other project"

	# a and b are on one network, on the two nodes.
	isolation_network "metrics-$sfx"
	net=$created_id
	isolation_session "metrics-a-$sfx" "$net"
	a=$created_id
	b=$(call_api "$token" POST /sessions 201 "$(session_body "metrics-b-$sfx" "" | jq --arg g "$group_b" --arg n "$net" '.resource_group_id = $g | .network_id = $n')" | id_of) || smoke_fail "create the session of kernel-b"
	smoke_sessions="$smoke_sessions $b"
	poll_until "the session of kernel-b to be running" 90 state_is "/sessions/$b" running
	isolation_session "metrics-c-$sfx" "" "$other"
	c=$created_id
	pod=$(kernel_pod "$a")
	for got in "$a" "$b" "$c"; do
		kc --request-timeout=30s exec -n "$namespace" "$(kernel_pod "$got")" -c kernel -- sh -c 'nohup sh -c "while :; do :; done" >/dev/null 2>&1 &' || smoke_fail "use CPU in the session $got"
	done

	send_traffic "$b" "$a" || smoke_fail "send from the session $a to $b"
	# Written to the disk of the container, not to a tmpfs, over one file so that it stays small.
	kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- sh -c 'nohup sh -c "while true; do dd if=/dev/zero of=/tmp/bai-smoke-io bs=1M count=8 conv=fsync; sleep 1; done" >/dev/null 2>&1 &' || smoke_fail "write to the disk in the session $a"

	echo "1. CPU and memory of a session through GraphQL"
	poll_until "the CPU and memory series of the session $a" 180 metrics_ready "$a"
	limit=$(kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- cat /sys/fs/cgroup/memory.max)
	[ "$limit" = "$session_mem" ] || smoke_fail "the kernel of $a has the memory limit $limit, want $session_mem"
	jq -e --argjson limit "$limit" '
		(map({key: (.container_metric_name + "/" + .value_type), value: .value}) | from_entries) as $v |
		$v["cpu_util/capacity"] == 1000 and $v["mem/capacity"] == $limit and
		$v["mem/current"] > 0 and
		(($v["cpu_util/pct"] - $v["cpu_util/current"] / 10) | fabs) < 0.001 and
		(($v["mem/pct"] - $v["mem/current"] * 100 / $limit) | fabs) < 0.001' <<<"$read_metrics" >/dev/null ||
		smoke_fail "the values of $a are wrong: $read_metrics"
	jq -e --arg p "$BAI_LOCAL_PROJECT_ID" --arg g "$group_a" 'all(.[]; .backendai_project_id == $p and .backendai_resource_group_id == $g and .backendai_deployment_id == "undefined")' <<<"$read_metrics" >/dev/null ||
		smoke_fail "the labels of $a are wrong: $read_metrics"
	echo "  $(jq -c 'map({(.container_metric_name + "/" + .value_type): .value}) | add' <<<"$read_metrics")"

	echo "2. network and disk through GraphQL"
	# Far above the traffic of a session that sends nothing.
	poll_until "the net_tx of the session $a" 180 metric_above "$a" net_tx 100000
	poll_until "the net_rx of the session $b" 180 metric_above "$b" net_rx 100000
	poll_until "the io_write of the session $a" 180 metric_above "$a" io_write 0
	written=$(metric_value "$a" io_write) || smoke_fail "read the io_write of $a"
	# The bytes are cumulative: they grow while the session writes.
	poll_until "the io_write of the session $a to grow" 90 metric_above "$a" io_write "$(jq -n --argjson w "$written" '$w + 8388608')"
	echo "  net_tx $(metric_value "$a" net_tx), net_rx $(metric_value "$b" net_rx), io_write $(metric_value "$a" io_write)"

	echo "3. the scopes"
	scope_sessions_are "{\"projectId\":\"$BAI_LOCAL_PROJECT_ID\"}" "$a $b" "$c" project_id "$BAI_LOCAL_PROJECT_ID"
	scope_sessions_are "{\"projectId\":\"$other\"}" "$c" "$a $b" project_id "$other"
	scope_sessions_are "{\"resourceGroupId\":\"$group_b\"}" "$b" "$a $c" resource_group_id "$group_b"
	scope_sessions_are "{\"resourceGroupId\":\"$group_a\"}" "$a $c" "$b" resource_group_id "$group_a"
	agent_a=$(node_agent "$pod") || smoke_fail "read the agent id of the node of $a"
	agent_b=$(node_agent "$(kernel_pod "$b")") || smoke_fail "read the agent id of the node of $b"
	[ -n "$agent_a" ] && [ -n "$agent_b" ] && [ "$agent_a" != "$agent_b" ] || smoke_fail "the nodes of $a and $b have the agent ids '$agent_a' and '$agent_b'"
	scope_sessions_are "{\"agentId\":\"$agent_a\"}" "$a $c" "$b"
	scope_sessions_are "{\"agentId\":\"$agent_b\"}" "$b" "$a $c"

	echo "4. no series of a Pod Backend.AI did not make"
	url="http://127.0.0.1:$metrics_port/api/v1"
	got=$(curl -fsS --max-time 30 "$url/series" --data-urlencode "match[]={backendai_session_id=\"$stray_id\"}" | jq -c .data) || smoke_fail "read the series of VictoriaMetrics"
	[ "$got" = '[]' ] || smoke_fail "VictoriaMetrics holds series of the unmanaged Pod: $got"
	got=$(curl -fsS --max-time 30 "$url/label/__name__/values" | jq -c .data) || smoke_fail "read the names of VictoriaMetrics"
	# The metric of smoke_otlp_metrics of a run before.
	got=$(jq -c --arg m "$otlp_metric" '[.[] | select(. != $m)]' <<<"$got")
	# The series of node-exporter are stored as they are.
	if node_metrics_on; then
		got=$(jq -c '[.[] | select(startswith("node_") | not)]' <<<"$got")
	fi
	[ "$got" = '["backendai_container_utilization"]' ] || smoke_fail "VictoriaMetrics holds other metrics: $got"
	kc delete pod "$stray" -n "$namespace" --wait=false >/dev/null || smoke_fail "delete the unmanaged Pod"
	smoke_pods=${smoke_pods/ $stray/}
	answer="backendai_container_utilization alone"
	if node_metrics_on; then
		answer="backendai_container_utilization and the node_* of node-exporter alone"
	fi
	echo "  the store holds $answer, none of the session id of the unmanaged Pod"

	echo "5. no connection from a kernel to VictoriaMetrics"
	vm_pod=$(kc get pods -n bai-metrics -l app=victoriametrics -o jsonpath='{.items[0].status.podIP}')
	vm_service=$(kc get service victoriametrics -n bai-metrics -o jsonpath='{.spec.clusterIP}')
	# The control: CoreDNS, in another namespace with no NetworkPolicy, by its Pod and its Service.
	dns_pod=$(kc get pods -n kube-system -l k8s-app=kube-dns -o jsonpath='{.items[0].status.podIP}')
	dns_service=$(kc get service kube-dns -n kube-system -o jsonpath='{.spec.clusterIP}')
	for got in "$dns_pod" "$dns_service"; do
		poll_until "the kernel of $a to reach $got" 30 kernel_reaches "$pod" "http://$got:9153/metrics"
	done
	for got in "$vm_pod" "$vm_service"; do
		answer=$(kernel_connection "$pod" "http://$got:8428/health") || smoke_fail "connect from the kernel of $a to $got"
		[ "$answer" = refused ] || smoke_fail "the kernel of $a to VictoriaMetrics at $got: $answer, want refused"
	done
	echo "  refused at $vm_pod and $vm_service, answered by CoreDNS"

	echo "6. metrics a kernel sends over OTLP"
	smoke_otlp_metrics "$pod" "$c" "$agent_a" "$sfx"

	if node_metrics_on; then
		smoke_node_metrics "$pod" "$(kernel_pod "$b")" "$agent_a" "$agent_b"
	else
		echo "node metrics: skipped (the stack was made without BAI_K8S_NODE_METRICS=1)"
	fi

	for got in $a $b $c; do
		call_api "$token" POST "/sessions/$got/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the session $got"
	done
	for got in $a $b $c; do
		poll_until "the session $got to be terminated" 90 state_is "/sessions/$got" terminated
		smoke_sessions=${smoke_sessions/ $got/}
	done
	project_membership "$other" leave >/dev/null || smoke_fail "leave the other project"
	smoke_joined_projects=${smoke_joined_projects/ $other/}
	call_api "$token" POST "/networks/$net/purge" 202 >/dev/null || smoke_fail "purge the network $net"
	poll_until "the network $net and its objects to be gone" 90 network_gone "$net"
	smoke_networks=${smoke_networks/ $net/}
	echo "session metrics: ok"
}

smoke_metrics() {
	metrics_on || die "the stack has no metrics: make it with BAI_K8S_METRICS=1 $0 up"
	smoke_setup
	smoke_session_metrics "$(date +%s)-$RANDOM"
}

smoke_logs() {
	smoke_setup
	smoke_session_logs "$(date +%s)-$RANDOM"
}

# pod_names prints the names of the Pods of a session.
pod_names() {
	kc get pods -n "$namespace" -l "backend.ai/session-id=$1" -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}'
}

# smoke_cluster runs a session of three kernels that names no network (a cluster size of three, or
# the kernel groups main 1 and sub 2) and checks what the kernels of one session need: the session
# owns a network whose headless Service exists, the Pods are in one PodGroup of three, every Pod
# runs, the main kernel resolves the others by their short hostnames, and after the end the network,
# its Service and the PodGroup are gone.
smoke_cluster() {
	local name=$1 mode=$2 session body network pod count min host kernels
	body=$(session_body "$name" "")
	if [ "$mode" = groups ]; then
		body=$(jq -n --arg n "$name" --arg p "$BAI_LOCAL_PROJECT_ID" --arg u "$BAI_LOCAL_USER_ID" --arg i "$BAI_LOCAL_IMAGE_ID" '
			def group($role; $count): {role: $role, replica_count: $count, image_id: $i,
				resources: [{slot_name: "cpu", quantity: "0.1"}, {slot_name: "mem", quantity: "67108864"}]};
			{project_id: $p, user_id: $u, name: $n, kernel_groups: [group("main"; 1), group("sub"; 2)]}')
	else
		body=$(jq '.cluster_size = 3' <<<"$body")
	fi
	session=$(call_api "$token" POST /sessions 201 "$body" | id_of) || smoke_fail "create the cluster session"
	smoke_sessions="$smoke_sessions $session"
	poll_until "the cluster session to be running" 120 state_is "/sessions/$session" running
	curl_api "$token" GET "/sessions/$session" >/dev/null
	network=$(jq -r '.network_id // ""' "$stack_dir/last.json")
	[ "$(jq -r .network_type "$stack_dir/last.json")" = volatile ] || smoke_fail "the cluster session $session is not volatile"
	[ -n "$network" ] || smoke_fail "the cluster session $session owns no network"
	kernels=$(kernel_ids "$session")
	[ "$(wc -w <<<"$kernels")" -eq 3 ] || smoke_fail "the cluster session $session has $(wc -w <<<"$kernels") kernels, want 3"
	[ "$(kc get service "n-$network" -n "$namespace" -o jsonpath='{.spec.clusterIP}')" = None ] || smoke_fail "the Service n-$network is not headless"
	min=$(kc get podgroup "$session" -n "$namespace" -o jsonpath='{.spec.schedulingPolicy.gang.minCount}')
	[ "$min" = 3 ] || smoke_fail "the PodGroup $session has minCount '$min', want 3"
	count=$(kc get pods -n "$namespace" -l "backend.ai/session-id=$session" -o json | jq '[.items[] | select(.status.phase == "Running" and .spec.schedulingGroup.podGroupName == "'"$session"'" and .spec.subdomain == "n-'"$network"'")] | length')
	[ "$count" = 3 ] || smoke_fail "$count Pods of the session $session run in the PodGroup and the network, want 3"
	pod=$(kc get pods -n "$namespace" -l "backend.ai/session-id=$session,backend.ai/kernel-role=main" -o jsonpath='{.items[0].metadata.name}')
	for host in sub1 sub2; do
		kc --request-timeout=30s exec -n "$namespace" "$pod" -c kernel -- ping -c 1 -W 3 "$host" >/dev/null || smoke_fail "the main kernel does not resolve and reach $host"
	done
	echo "cluster session $session ($mode): network $network, PodGroup of 3, 3 Pods running, main1 reaches sub1 and sub2 by the short hostname"
	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the cluster session"
	poll_until "the cluster session to be terminated" 120 state_is "/sessions/$session" terminated
	smoke_sessions=${smoke_sessions/ $session/}
	# shellcheck disable=SC2086
	poll_until "the Pods, the PodGroup and the Secrets of $session to be gone" 60 nothing_left_of "$session" $kernels
	poll_until "the Service and the network row of $session to be gone" 60 network_gone "$network"
	echo "cluster session $session: terminated, network $network purged"
}

# deployment_sessions prints the ids of the sessions of the replicas of a deployment, with the state
# when the second argument is a state (all of them when it is empty).
deployment_sessions() {
	sql -c "SELECT s.id FROM sessions s JOIN replicas r ON r.id = s.replica_id WHERE r.deployment_id = '$1' AND ('$2' = '' OR s.state = '$2') ORDER BY s.created_at"
}

# deployment_live prints the ids of the sessions of a deployment that are not ended.
deployment_live() {
	sql -c "SELECT s.id FROM sessions s JOIN replicas r ON r.id = s.replica_id WHERE r.deployment_id = '$1' AND s.state NOT IN ('terminated', 'cancelled') ORDER BY s.created_at"
}

# deployment_pods prints the names of the Pods of the sessions of a deployment, the ended sessions
# too.
deployment_pods() {
	local session
	for session in $(deployment_sessions "$1" ""); do
		pod_names "$session"
	done
}

# deployment_running_pods prints the names of the Pods of the sessions of a deployment that run.
deployment_running_pods() {
	local session
	for session in $(deployment_sessions "$1" ""); do
		kc get pods -n "$namespace" -l "backend.ai/session-id=$session" -o json | jq -r '.items[] | select(.status.phase == "Running") | .metadata.name'
	done
}

# count_is succeeds when the command prints the number of lines.
count_is() {
	local want=$1 got
	shift
	got=$("$@" | grep -c . || true)
	[ "$got" = "$want" ]
}

# deployment_ended succeeds when the deployment has no session that is not ended and no Pod.
deployment_ended() {
	count_is 0 deployment_live "$1" && count_is 0 deployment_pods "$1"
}

# deployment_replica_count prints the replica count of the deployment.
deployment_replica_count() {
	curl_api "$token" GET "/deployments/$1" >/dev/null
	jq -r .replica_count "$stack_dir/last.json"
}

# smoke_deployment runs a deployment of two replicas on a runtime variant and a model folder: two
# replica sessions run in two Pods; with the replica count 1 one session ends and its Pod is gone;
# the termination of the deployment ends the session that is left, and no Pod remains. The model
# definition of the request gives the service port: a runtime variant made here has none.
smoke_deployment() {
	local name=$1 variant folder deployment body sessions session kernels=
	variant=$(call_api "$token" POST /runtime-variants 201 "$(jq -n --arg n "$name" '{name: $n}')" | id_of) || smoke_fail "create the runtime variant"
	folder=$(call_api "$token" POST /vfolders 201 "$(jq -n --arg n "model-$name" --arg p "$BAI_LOCAL_PROJECT_ID" --arg v "$BAI_STORAGE_VOLUME_ID" \
		'{name: $n, project_id: $p, storage_volume_id: $v, default_mount_permission: "read_write"}')" | id_of) || smoke_fail "create the model folder"
	smoke_vfolders="$smoke_vfolders $folder"
	poll_until "the model folder to be ready" 40 state_is "/vfolders/$folder" ready
	body=$(jq -n --arg n "$name" --arg p "$BAI_LOCAL_PROJECT_ID" --arg g "$BAI_LOCAL_RESOURCE_GROUP_ID" --arg i "$BAI_LOCAL_IMAGE_ID" \
		--arg v "$variant" --arg f "$folder" --arg m "$mount_path" '
		{project_id: $p, resource_group_id: $g, name: $n, replica_count: 2,
		 initial_revision: {image_id: $i, runtime_variant_id: $v,
		   model_definition: {models: [{name: "smoke", service: {port: 8000}}]},
		   resource_slots: [{slot_name: "cpu", quantity: "0.1"}, {slot_name: "mem", quantity: "67108864"}],
		   model_mount_config: {vfolder_id: $f, mount_destination: $m, permission: "read_write"}}}')
	deployment=$(call_api "$token" POST /deployments 201 "$body" | id_of) || smoke_fail "create the deployment"
	smoke_deployments="$smoke_deployments $deployment"
	echo "deployment $deployment: created with 2 replicas"

	poll_until "the 2 replica sessions of the deployment to run" 180 count_is 2 deployment_sessions "$deployment" running
	poll_until "2 Pods of the deployment to run" 60 count_is 2 deployment_running_pods "$deployment"
	[ "$(sql -c "SELECT count(DISTINCT s.id) FROM sessions s JOIN replicas r ON r.id = s.replica_id WHERE r.deployment_id = '$deployment'")" = 2 ] || smoke_fail "the deployment $deployment has other sessions than its 2 replicas"
	echo "deployment $deployment: 2 replica sessions running, 2 Pods running"

	call_api "$token" PATCH "/deployments/$deployment" 200 '{"replica_count": 1}' >/dev/null || smoke_fail "change the replica count"
	poll_until "1 replica session of the deployment to be left" 180 count_is 1 deployment_live "$deployment"
	poll_until "1 Pod of the deployment to be left" 120 count_is 1 deployment_pods "$deployment"
	poll_until "the left replica session to run" 60 count_is 1 deployment_sessions "$deployment" running
	echo "deployment $deployment: replica count 1, 1 session and 1 Pod left"

	sessions=$(deployment_sessions "$deployment" "")
	for session in $sessions; do
		kernels="$kernels $(kernel_ids "$session")"
	done
	call_api "$token" POST "/deployments/$deployment/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the deployment"
	poll_until "the replica sessions and the Pods of the deployment to be gone" 240 deployment_ended "$deployment"
	for session in $sessions; do
		[ "$(sql -c "SELECT state FROM sessions WHERE id = '$session'")" = terminated ] || smoke_fail "the session $session of the deployment is not terminated"
		# shellcheck disable=SC2086
		poll_until "the Pods, the PodGroup and the Secrets of $session to be gone" 60 nothing_left_of "$session" $kernels
	done
	poll_until "the deployment to be terminated" 120 state_is "/deployments/$deployment" terminated
	smoke_deployments=${smoke_deployments/ $deployment/}
	echo "deployment $deployment: terminated, replica sessions ended, no Pod left"
	call_api "$token" POST "/vfolders/$folder/delete" 200 >/dev/null || smoke_fail "delete the model folder"
	call_api "$token" POST "/vfolders/$folder/purge" 202 >/dev/null || smoke_fail "purge the model folder"
	poll_until "the model folder to be gone" 40 status_is "/vfolders/$folder" 404
	smoke_vfolders=${smoke_vfolders/ $folder/}
}

# network_gone succeeds when the row and the Service of the network are gone.
network_gone() {
	[ "$(sql -c "SELECT count(*) FROM networks WHERE id = '$1'")" = 0 ] && ! kc get service "n-$1" -n "$namespace" >/dev/null 2>&1 && ! kc get networkpolicy "np-$1" -n "$namespace" >/dev/null 2>&1
}

# --- smoke: the public addresses of sessions ---

# address_status asks the path ($2, / when left out) of the address of the subdomain ($1) through the
# Gateway, keeps the body in $stack_dir/address.body and prints the status (000 with no answer).
address_status() {
	curl -sS --connect-timeout 5 --max-time 10 --cacert "$stack_dir/gateway.crt" --connect-to "::127.0.0.1:$gateway_port" \
		-o "$stack_dir/address.body" -w '%{http_code}' "https://$1.$wildcard_domain${2:-/}" 2>/dev/null || true
}

# address_is succeeds when the address of the subdomain ($1) answers the status ($2) and, with a
# port ($3), the body the main kernel serves on it.
address_is() {
	[ "$(address_status "$1")" = "$2" ] || return 1
	[ -z "${3:-}" ] || [ "$(cat "$stack_dir/address.body")" = "$main_hostname $3" ]
}

# wait_address waits until address_is succeeds and prints the answer.
wait_address() {
	local from=$SECONDS
	poll_until "the address $1 to answer $2${3:+ with the body of the port $3}" 60 address_is "$@"
	echo "  GET https://$1.$wildcard_domain/ -> $2 after $((SECONDS - from))s$([ "$2" != 200 ] || printf ', body %s' "$(cat "$stack_dir/address.body")")"
}

# address_routes and address_services print the names of the HTTPRoutes of the frontends and of the
# app Services of sessions, in one line.
address_routes() {
	kc get httproutes -n "$namespace" -o json | jq -r '[.items[].metadata.name | select(startswith("app-"))] | join(" ")'
}

address_services() {
	kc get services -n "$namespace" -o json | jq -r '[.items[].metadata.name | select(startswith("sn-"))] | join(" ")'
}

print_address_objects() {
	echo "  $1: HTTPRoutes [$(address_routes)] Services [$(address_services)]"
}

# object_gone succeeds when the lookup of the kind ($1) and name ($2) succeeds and finds nothing.
object_gone() {
	local found
	found=$(kc get "$1" "$2" -n "$namespace" --ignore-not-found -o name) && [ -z "$found" ]
}

route_gone() {
	object_gone httproute "app-$1"
}

session_service_gone() {
	object_gone service "sn-$1"
}

# frontend_of prints the id of the ingress frontend of the session ($1) of the app ($2).
frontend_of() {
	call_api "$token" POST "/sessions/$1/ingress-frontends/search" 200 '{}' | jq -er --arg a "$2" '.items[] | select(.app_name == $a) | .id'
}

frontends_applied() {
	call_api "$token" POST "/sessions/$1/ingress-frontends/search" 200 '{}' | jq -e '(.items | length) == 2 and all(.items[]; .state == "applied")'
}

# address_session creates a session with the preopen ports of the kernel image and a public address
# of each, waits until the addresses are applied and sets created_id. Args: name, subdomain of each
# port, ingress gateway group.
address_session() {
	local name=$1 sub_a=$2 sub_b=$3 group=$4 body id
	body=$(session_body "$name" "" | jq --arg g "$group" --arg a "$sub_a" --arg b "$sub_b" \
		--argjson pa "${app_ports[0]}" --argjson pb "${app_ports[1]}" \
		'.preopen_ports = [$pa, $pb]
		 | .runs_image_command = true
		 | .ingress_frontends = [{app_name: ($pa | tostring), ingress_gateway_group_id: $g, subdomain: $a},
		                         {app_name: ($pb | tostring), ingress_gateway_group_id: $g, subdomain: $b}]')
	id=$(call_api "$token" POST /sessions 201 "$body" | id_of) || smoke_fail "create the session $name with addresses"
	smoke_sessions="$smoke_sessions $id"
	poll_until "the session $name to be running" 90 state_is "/sessions/$id" running
	poll_until "the addresses of $name to be applied" 60 frontends_applied "$id"
	created_id=$id
}

# wait_address_end waits until the HTTPRoutes of the frontends and the Service of the ended session
# ($1) are gone, and checks that they stayed for the grace time of the release job, one minute from
# the end. The end is seen here up to a poll (one second and a request, longer on a loaded machine)
# after it happened, so the bound is 50 seconds: 10 are left for that, and a delete without the grace
# time comes within a pass of the job (15 seconds). Args: session id, time of the end request in
# SECONDS, subdomain of each port, frontend ids.
wait_address_end() {
	local session=$1 from=$2 sub_a=$3 sub_b=$4 id ended took
	shift 4
	poll_until "the session $session to be terminated" 90 state_is "/sessions/$session" terminated
	ended=$SECONDS
	smoke_sessions=${smoke_sessions/ $session/}
	echo "  terminated $((ended - from))s after the end request"
	print_address_objects "right after the end"
	for id in "$@"; do
		poll_until "the HTTPRoute app-$id to be deleted" 120 route_gone "$id"
		took=$((SECONDS - ended))
		[ "$took" -ge 50 ] || smoke_fail "the HTTPRoute app-$id of $session was gone ${took}s after the end, before the grace time"
	done
	poll_until "the Service sn-$session to be deleted" 120 session_service_gone "$session"
	took=$((SECONDS - ended))
	[ "$took" -ge 50 ] || smoke_fail "the Service of $session was gone ${took}s after the end, before the grace time"
	print_address_objects "${took}s after the end"
	wait_address "$sub_a" 404
	wait_address "$sub_b" 404
}

# use_public_gateway sets wildcard_domain and public_group to those of local-public-a, which `up`
# made.
use_public_gateway() {
	[ -n "${BAI_LOCAL_GATEWAY_GROUP_A_ID:-}" ] || smoke_fail "the stack has no public Gateway: run down and up"
	address_ready "$gateway_port" "$gateway_domain_a" || smoke_fail "local-public-a does not answer on 127.0.0.1:$gateway_port: run down and up"
	wildcard_domain=$gateway_domain_a
	public_group=$BAI_LOCAL_GATEWAY_GROUP_A_ID
}

# smoke_session_address checks the public addresses of sessions on the public ingress gateway group
# of local-public-a: the addresses answer, answer 503 while the session is
# stopped, one is released alone, the end of the session deletes the routes and the Service and frees
# the names, and the same after a forced end with the worker killed and started again.
smoke_session_address() {
	local sfx=$1 group name sub_a sub_b session route_a route_b from kernels
	echo "session addresses:"
	use_public_gateway
	group=$public_group

	name=addr-$sfx
	sub_a=a-$sfx
	sub_b=b-$sfx

	echo "1. public addresses answer, and 503 while the session is stopped"
	address_session "$name" "$sub_a" "$sub_b" "$group"
	session=$created_id
	route_a=$(frontend_of "$session" "${app_ports[0]}")
	route_b=$(frontend_of "$session" "${app_ports[1]}")
	print_address_objects "session $session, frontends $route_a $route_b"
	wait_address "$sub_a" 200 "${app_ports[0]}"
	wait_address "$sub_b" 200 "${app_ports[1]}"
	from=$SECONDS
	call_api "$token" POST "/sessions/$session/stop" 202 >/dev/null || smoke_fail "stop the session"
	poll_until "the session to be stopped" 90 state_is "/sessions/$session" stopped
	echo "  stopped after $((SECONDS - from))s"
	print_address_objects "stopped"
	wait_address "$sub_a" 503
	wait_address "$sub_b" 503
	from=$SECONDS
	call_api "$token" POST "/sessions/$session/start" 202 >/dev/null || smoke_fail "start the session"
	poll_until "the session to be running again" 90 state_is "/sessions/$session" running
	echo "  running again after $((SECONDS - from))s"
	wait_address "$sub_a" 200 "${app_ports[0]}"
	wait_address "$sub_b" 200 "${app_ports[1]}"

	echo "2. the release of one address deletes its HTTPRoute alone"
	from=$SECONDS
	call_api "$token" POST "/ingress-frontends/$route_a/purge" 202 >/dev/null || smoke_fail "release the address $sub_a"
	poll_until "the HTTPRoute app-$route_a to be deleted" 120 route_gone "$route_a"
	echo "  app-$route_a deleted $((SECONDS - from))s after the release"
	print_address_objects "after the release"
	kc get httproute "app-$route_b" -n "$namespace" >/dev/null || smoke_fail "the HTTPRoute of the other address is gone"
	kc get service "sn-$session" -n "$namespace" >/dev/null || smoke_fail "the Service of the session is gone"
	wait_address "$sub_a" 404
	wait_address "$sub_b" 200 "${app_ports[1]}"

	echo "3. the end of the session deletes the routes left and its Service, and frees the names"
	from=$SECONDS
	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the session"
	wait_address_end "$session" "$from" "$sub_a" "$sub_b" "$route_b"
	address_session "$name" "$sub_a" "$sub_b" "$group"
	session=$created_id
	echo "  a session named $name with the subdomains $sub_a and $sub_b is made again: $session"
	wait_address "$sub_a" 200 "${app_ports[0]}"
	wait_address "$sub_b" 200 "${app_ports[1]}"

	echo "4. a forced end with the worker killed and started again right after it"
	route_a=$(frontend_of "$session" "${app_ports[0]}")
	route_b=$(frontend_of "$session" "${app_ports[1]}")
	print_address_objects "session $session, frontends $route_a $route_b"
	from=$SECONDS
	call_api "$token" POST "/sessions/$session/terminate" 202 '{"force":true}' >/dev/null || smoke_fail "terminate the session by force"
	pid_running worker || smoke_fail "the worker is not running"
	kill -9 "$(cat "$stack_dir/worker.pid")"
	poll_until "the killed worker to end" 10 worker_stopped
	cp "$stack_dir/worker.log" "$stack_dir/worker.killed.log"
	start_worker
	echo "  the worker was killed and started again $((SECONDS - from))s after the end request"
	wait_address_end "$session" "$from" "$sub_a" "$sub_b" "$route_a" "$route_b"
	kernels=$(kernel_ids "$session")
	[ -n "$kernels" ] || smoke_fail "the session $session has no kernel"
	# shellcheck disable=SC2086
	poll_until "the Pods, the PodGroup and the Secrets of $session to be gone" 60 nothing_left_of "$session" $kernels
	address_session "$name" "$sub_a" "$sub_b" "$group"
	session=$created_id
	echo "  a session named $name with the subdomains $sub_a and $sub_b is made again: $session"
	wait_address "$sub_a" 200 "${app_ports[0]}"
	route_a=$(frontend_of "$session" "${app_ports[0]}")
	route_b=$(frontend_of "$session" "${app_ports[1]}")
	from=$SECONDS
	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the last session"
	wait_address_end "$session" "$from" "$sub_a" "$sub_b" "$route_a" "$route_b"

	echo "session addresses: ok"
}

# --- smoke: the apps of a session ---

# app_session creates a session of the Jupyter image whose apps jupyter and ttyd take their address in
# the ingress gateway group when they are started, waits for it to run and sets created_id. Args:
# name, ingress gateway group.
app_session() {
	local name=$1 group=$2 body id
	body=$(session_body "$name" "" | jq --arg i "$BAI_LOCAL_JUPYTER_IMAGE_ID" --arg g "$group" \
		--arg c "$jupyter_cpu" --arg m "$jupyter_mem" \
		'.image_id = $i
		 | .resources = [{slot_name: "cpu", quantity: $c}, {slot_name: "mem", quantity: $m}]
		 | .ingress_frontends = [{app_name: "jupyter", ingress_gateway_group_id: $g},
		                         {app_name: "ttyd", ingress_gateway_group_id: $g}]')
	id=$(call_api "$token" POST /sessions 201 "$body" | id_of) || smoke_fail "create the session $name"
	smoke_sessions="$smoke_sessions $id"
	poll_until "the session $name to be running" 120 state_is "/sessions/$id" running
	created_id=$id
}

# app_request_done succeeds when the request ($2) of an app of the session ($1) succeeded or failed.
app_request_done() {
	call_api "$token" POST "/sessions/$1/apps/requests/search" 200 '{}' |
		jq -e --arg r "$2" '.items[] | select(.id == $r) | .status == "succeeded" or .status == "failed"'
}

# app_frontend prints the field ($3) of the applied ingress frontend of the app ($2) of the session
# ($1), and fails without one.
app_frontend() {
	call_api "$token" POST "/sessions/$1/ingress-frontends/search" 200 '{}' |
		jq -er --arg a "$2" --arg f "$3" '.items[] | select(.app_name == $a and .state == "applied") | .[$f]'
}

# start_app starts the app ($2) of the session ($1) through the API, which makes its ingress, and
# sets app_subdomain to the name of its address.
start_app() {
	local session=$1 app=$2 request from=$SECONDS
	call_api "$token" POST "/sessions/$session/ingress-frontends/search" 200 '{}' |
		jq -e --arg a "$app" 'all(.items[]; .app_name != $a)' >/dev/null || smoke_fail "the app $app has an address before its start"
	request=$(call_api "$token" POST "/sessions/$session/apps/start" 202 "$(jq -n --arg n "$app" '{name: $n}')" | id_of) ||
		smoke_fail "request the start of $app"
	poll_until "the start of $app to end" 90 app_request_done "$session" "$request"
	call_api "$token" POST "/sessions/$session/apps/requests/search" 200 '{}' |
		jq -e --arg r "$request" '.items[] | select(.id == $r) | .status == "succeeded"' >/dev/null ||
		smoke_fail "the start of $app failed: $(jq -r --arg r "$request" '.items[] | select(.id == $r) | .error_message // ""' "$stack_dir/last.json")"
	poll_until "the address of $app to be applied" 60 app_frontend "$session" "$app" subdomain
	app_subdomain=$(app_frontend "$session" "$app" subdomain)
	echo "  $app started and its address applied after $((SECONDS - from))s: https://$app_subdomain.$wildcard_domain/"
}

# app_answers succeeds when the path ($2) of the address of the subdomain ($1) answers 200 with a body
# the jq filter ($3) accepts.
app_answers() {
	[ "$(address_status "$1" "$2")" = 200 ] && jq -e "$3" "$stack_dir/address.body"
}

# frontends_released succeeds when the session ($1) has no ingress frontend left.
frontends_released() {
	call_api "$token" POST "/sessions/$1/ingress-frontends/search" 200 '{}' | jq -e '.items | length == 0'
}

# end_app_session terminates the session ($1) of app_session and waits until its addresses are
# released, about a minute after its end.
end_app_session() {
	local session=$1
	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the session"
	poll_until "the session to be terminated" 90 state_is "/sessions/$session" terminated
	smoke_sessions=${smoke_sessions/ $session/}
	poll_until "the addresses of the session to be released" 150 frontends_released "$session"
}

# smoke_apps starts Jupyter and the terminal of a session of the Jupyter image and reaches both at
# their addresses.
smoke_apps() {
	local sfx=$1 session
	echo "apps of a session:"
	use_public_gateway
	app_session "apps-$sfx" "$public_group"
	session=$created_id

	start_app "$session" jupyter
	# The path needs a login, so its answer also tells that no token is asked.
	poll_until "Jupyter to answer at its address" 60 app_answers "$app_subdomain" /api/status 'has("started")'
	echo "  GET /api/status -> 200 $(jq -c '{started, kernels}' "$stack_dir/address.body")"
	[ "$(address_status "$app_subdomain" /api)" = 200 ] || smoke_fail "GET /api of Jupyter did not answer 200"
	echo "  GET /api -> 200 $(jq -c . "$stack_dir/address.body")"

	start_app "$session" ttyd
	poll_until "ttyd to answer at its address" 60 app_answers "$app_subdomain" /token 'has("token")'
	[ "$(address_status "$app_subdomain")" = 200 ] || smoke_fail "GET / of ttyd did not answer 200"
	grep -q ttyd "$stack_dir/address.body" || smoke_fail "the page at the address of ttyd is not of ttyd"
	echo "  GET / of ttyd -> 200, the page of ttyd"

	end_app_session "$session"
	echo "apps of a session: ok"
}

# smoke_terminal starts the terminal of a session and keeps its websocket with no input (tools/ttydidle).
smoke_terminal() {
	local sfx session
	smoke_setup
	require go
	sfx=$(date +%s)-$RANDOM
	echo "terminal with no input:"
	use_public_gateway
	app_session "terminal-$sfx" "$public_group"
	session=$created_id
	start_app "$session" ttyd
	poll_until "ttyd to answer at its address" 60 app_answers "$app_subdomain" /token 'has("token")'
	go -C "$repo_root" run ./tools/ttydidle -url "wss://$app_subdomain.$wildcard_domain/ws" \
		-connect "127.0.0.1:$gateway_port" -ca "$stack_dir/gateway.crt" || smoke_fail "the terminal did not stay"
	end_app_session "$session"
	echo "terminal with no input: ok"
}

# kc_has succeeds when the get names an object.
kc_has() {
	[ -n "$(kc get "$@" -o name)" ]
}

worker_stopped() {
	! pid_running worker
}

[ "$#" -ge 1 ] || usage
case "$1" in
up) up ;;
down) down ;;
status) status ;;
env) print_env ;;
token) new_token ;;
smoke) smoke ;;
smoke-address) smoke_address ;;
smoke-logs) smoke_logs ;;
smoke-metrics) smoke_metrics ;;
smoke-terminal) smoke_terminal ;;
logs)
	[ "$#" -eq 2 ] || usage
	case "$2" in
	manager | worker | logs-forward | metrics-forward) cat "$stack_dir/$2.log" ;;
	manager-api) kc logs "deployment/$manager_api" -n "$namespace" ;;
	*) usage ;;
	esac
	;;
*) usage ;;
esac
