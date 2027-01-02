#!/usr/bin/env bash
# Starts and stops a local Kubernetes cluster for the v2 Kubernetes runtime
# (BEP-1099). The cluster is a kind cluster of Kubernetes 1.37 with the Workload API
# and gang scheduling (PodGroup) enabled. It has two nodes of the label
# backend.ai/node-pool: the control-plane node with the value "kernel" and a worker node with
# "kernel-b", tainted with it. `up` installs the manifests of deploy/k8s/:
# the kernel namespace (Pod Security baseline), the ServiceAccount of the Manager
# worker, its Role and ClusterRole, a ReadWriteMany volume
# (PV and PVC `bai-volume-<volume id>`) backed by a host directory, and a fake GPU: the
# example DRA driver (deploy/k8s/local/dra-example-driver.yaml) that publishes one device
# of 80Gi memory with allowMultipleAllocations, as the driver and the DeviceClass gpu.example.com
# (an execution environment sets it as its GPU driver and DeviceClass). A session that asks
# `cuda.mem` runs on it without a GPU. `up` pulls the driver image
# registry.k8s.io/dra-example-driver/dra-example-driver. It also installs Envoy Gateway (the
# pinned release manifest, with the Gateway API CRDs, checked by its SHA-256) and the
# GatewayClass `eg` (deploy/k8s/local/envoy-gateway.yaml). It also collects the logs of kernels
# (BEP-1103) in the namespace bai-logs: VictoriaLogs (deploy/k8s/local/victorialogs.yaml) and an
# OpenTelemetry Collector on every node (deploy/k8s/local/otel-collector.yaml). VictoriaLogs
# accepts connections from the Collector alone; query it from the host with
#   kubectl port-forward -n bai-logs service/victorialogs 9428:9428
# With BAI_K8S_METRICS=1 it also collects the CPU, memory, network and disk metrics of
# kernels (BEP-1097):
# VictoriaMetrics in the namespace bai-metrics (deploy/k8s/local/victoriametrics.yaml), which the
# Collector alone reaches, and the metrics config of the Collector
# (deploy/k8s/local/otel-collector-metrics.yaml). A kernel also sends its own metrics over OTLP/HTTP
# to http://otel-collector-otlp.bai-logs.svc:4318; they get the ids of the Pod that connected. Query
# VictoriaMetrics from the host with
#   kubectl port-forward -n bai-metrics service/victoriametrics 8428:8428
# With BAI_K8S_NODE_METRICS=1 as well it collects the metrics of nodes: node-exporter on every node
# (deploy/k8s/local/node-exporter.yaml), which the Collector alone reaches, and
# deploy/k8s/local/otel-collector-node-metrics.yaml.
# The metrics config also reads the dcgm-exporter Pods of each node. With BAI_K8S_GPU_METRICS=1 as
# well as BAI_K8S_METRICS=1 it installs dcgm-exporter (deploy/k8s/local/dcgm-exporter.yaml) on the
# nodes of the label nvidia.com/gpu.present=true; the kind nodes have no GPU.
#
# Subcommands:
#   up          create the cluster and install the manifests
#   down        stop the Storage Proxy, delete the cluster, its kubeconfig and the host
#               directory of the volume
#   env         print the kube API address, the CA certificate and a ServiceAccount token,
#               and the Storage Proxy values when proxy-up ran
#   proxy-up    build and start a Storage Proxy (BEP-1100) on the volume directory of the
#               cluster: the root of its volume is <volume dir>/<volume id>, the host
#               directory the PV of the volume points to. It does not need the cluster
#   proxy-down  stop the Storage Proxy and delete its files (the volume directory stays)
#   proxy-env   print the Storage Proxy values only
#
# proxy-up also requires go, curl and uuidgen.
#
# `env` prints the values of the Kubernetes runtime config of the Manager worker
# (API address, CA certificate, token) and of its Storage Proxy config: BAI_STORAGE_PROXY_API,
# _ID, _TOKEN, _WORKER_KEY_BASE64 (the worker key, version 1) and _UID (the uid of the folders),
# the client listener values BAI_STORAGE_PROXY_CLIENT_API, _NAME (the aud of the file tokens),
# _FILE_TOKEN_KID and _FILE_TOKEN_KEY_BASE64 (the signing key, made by proxy-up),
# and BAI_STORAGE_VOLUME_NAME, _ID, _DIR (the host directory of the volume root) and
# BAI_STORAGE_DATA_GID. The output goes to stdout only; never commit it.
#
# Requires docker (or OrbStack), kind, kubectl and curl. Run from any directory.
#
# The script does not touch ~/.kube/config. It uses its own kubeconfig file,
# <state dir>/kubeconfig. For manual kubectl use:
#   export KUBECONFIG=${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/<cluster name>/kubeconfig
#
# Kernel images: the cluster cannot pull a local image. Load it into the node
# before a session uses it:
#   kind load docker-image <image> --name <cluster name>
#
# Environment variables:
#   BAI_K8S_CLUSTER     cluster name (default bai-local)
#   BAI_K8S_NODE_IMAGE  kind node image (default kindest/node:v1.37.0)
#   BAI_K8S_VOLUME_ID   UUID of the PV and PVC; it must match the storage volume
#                       registered in the Manager (default 019b0000-0000-7000-8000-000000000001)
#   BAI_K8S_VOLUME_DIR  absolute host directory of the volume roots
#                       (default <state dir>/volumes, <state dir> is
#                       ${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/<cluster name>).
#                       `up` marks a new or empty directory with the file .bai-local-k8s
#                       and refuses any other directory. `down` deletes only the volume
#                       directory of the volume id, the marker and the empty directory.
#                       `/`, $HOME, its parent, the cache root and symlinks are refused.
#   BAI_K8S_TOKEN_TTL   lifetime of the token `env` prints (default 1h)
#   BAI_K8S_METRICS     1 makes `up` install the collection of metrics (default off; no other value)
#   BAI_K8S_NODE_METRICS  1 makes `up` also install the collection of the metrics of nodes; needs
#                       BAI_K8S_METRICS=1 (default off; no other value)
#   BAI_K8S_GPU_METRICS  1 makes `up` also install dcgm-exporter on GPU nodes; needs
#                       BAI_K8S_METRICS=1 (default off; no other value)
#   BAI_K8S_PORT_MAPPINGS  "<host port>:<node port> ..." that `up` maps from 127.0.0.1 of the host
#                       to node ports of the control-plane node (default none)
#   BAI_STORAGE_PROXY_PORT  port of the Storage Proxy api on 127.0.0.1 (default 6022)
#   BAI_STORAGE_PROXY_CLIENT_PORT  port of the client listener of the Storage Proxy api on
#                       127.0.0.1 (default 6021)
#   BAI_STORAGE_PROXY_ALLOWED_ORIGIN  origin of the WebUI that may call the client listener from a
#                       browser (default http://localhost:9081)
#   BAI_STORAGE_VOLUME_NAME name of the volume in the Storage Proxy; the Manager worker
#                       names the same volume (default local)
#   BAI_STORAGE_DATA_GID    group of every vfolder directory, one the user belongs to
#                       (default the main group of the user). The Storage Proxy runs as the
#                       user that runs proxy-up, which must not be root; the uid of the folders
#                       is that user's
set -euo pipefail

cluster=${BAI_K8S_CLUSTER:-bai-local}
node_image=${BAI_K8S_NODE_IMAGE:-kindest/node:v1.37.0}
volume_id=${BAI_K8S_VOLUME_ID:-019b0000-0000-7000-8000-000000000001}
token_ttl=${BAI_K8S_TOKEN_TTL:-1h}
metrics=${BAI_K8S_METRICS:-}
node_metrics=${BAI_K8S_NODE_METRICS:-}
gpu_metrics=${BAI_K8S_GPU_METRICS:-}
port_mappings=${BAI_K8S_PORT_MAPPINGS:-}
namespace=bai-kernel
service_account=bai-manager-worker
marker=.bai-local-k8s
# The checksum is of this version: change both together.
envoy_gateway_version=v1.10.1
envoy_gateway_sha256=fee298f4b50aecf1e61a356ca89df7efa12b07e897ed1e1a86f57e9fbe0ffb70

cache_root=${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s
state_dir=$cache_root/$cluster
kubeconfig=$state_dir/kubeconfig
default_volume_dir=$state_dir/volumes
volume_dir=${BAI_K8S_VOLUME_DIR:-$default_volume_dir}
if [ "$volume_dir" != / ]; then
	volume_dir=${volume_dir%/}
fi
work=
proxy_dir=$state_dir/storage-proxy
proxy_port=${BAI_STORAGE_PROXY_PORT:-6022}
proxy_client_port=${BAI_STORAGE_PROXY_CLIENT_PORT:-6021}
proxy_origin=${BAI_STORAGE_PROXY_ALLOWED_ORIGIN:-http://localhost:9081}
# The name of the Storage Proxy is the aud of the file tokens.
proxy_name=local
file_token_kid=local-1
volume_name=${BAI_STORAGE_VOLUME_NAME:-local}
data_gid=${BAI_STORAGE_DATA_GID:-$(id -g)}

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
manifests=$script_dir/../deploy/k8s

usage() {
	echo "usage: $0 up|down|env|proxy-up|proxy-down|proxy-env" >&2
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

cluster_exists() {
	kind get clusters 2>/dev/null | grep -qx "$cluster"
}

validate() {
	[[ -z $metrics || $metrics = 1 ]] || die "BAI_K8S_METRICS must be 1 or unset: $metrics"
	[[ -z $node_metrics || $node_metrics = 1 ]] || die "BAI_K8S_NODE_METRICS must be 1 or unset: $node_metrics"
	[[ -z $gpu_metrics || $gpu_metrics = 1 ]] || die "BAI_K8S_GPU_METRICS must be 1 or unset: $gpu_metrics"
	[[ $cluster =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || die "BAI_K8S_CLUSTER must be a DNS label: $cluster"
	[[ $volume_id =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] || die "BAI_K8S_VOLUME_ID must be a lowercase UUID: $volume_id"
	[[ $volume_dir == /* ]] || die "BAI_K8S_VOLUME_DIR must be an absolute path: $volume_dir"
	[[ $volume_dir != *[\|\&\\]* && $volume_dir != *": "* && $volume_dir != *" #"* && $volume_dir != *$'\n'* ]] ||
		die "BAI_K8S_VOLUME_DIR must not contain | & backslash, ': ', ' #' or a newline: $volume_dir"
	[[ $port_mappings =~ ^(\ *[1-9][0-9]{0,4}:[1-9][0-9]{0,4})*\ *$ ]] ||
		die "BAI_K8S_PORT_MAPPINGS must be '<host port>:<node port> ...': $port_mappings"
	local mapping
	for mapping in $port_mappings; do
		((${mapping%:*} <= 65535)) || die "BAI_K8S_PORT_MAPPINGS has a host port over 65535: $mapping"
		((${mapping#*:} >= 30000 && ${mapping#*:} <= 32767)) ||
			die "BAI_K8S_PORT_MAPPINGS has a node port outside 30000-32767: $mapping"
	done
}

# write_kind_config prints the kind config: the volume directory and, with
# BAI_K8S_PORT_MAPPINGS, the port mappings of the control-plane node.
write_kind_config() {
	local mapping ports=$work/port-mappings.yaml
	: >"$ports"
	if [[ $port_mappings == *:* ]]; then
		echo "    extraPortMappings:" >>"$ports"
		for mapping in $port_mappings; do
			printf '      - {listenAddress: 127.0.0.1, hostPort: %s, containerPort: %s, protocol: TCP}\n' \
				"${mapping%:*}" "${mapping#*:}" >>"$ports"
		done
	fi
	sed -e "s|__HOST_DIR__|$volume_dir|" -e "/^ *# __PORT_MAPPINGS__$/r $ports" -e "/^ *# __PORT_MAPPINGS__$/d" \
		"$manifests/local/kind-cluster.yaml"
}

# unsafe_dir returns 0 when the directory must never be used or deleted.
# It fails closed: a path it cannot resolve is unsafe.
unsafe_dir() {
	local dir=${1%/} real refused
	[ -n "$dir" ] || return 0
	[ ! -L "$dir" ] || return 0
	real=$(realpath "$dir" 2>/dev/null) || return 0
	for refused in / /Users /home "$HOME" "$(dirname "$HOME")" "$cache_root" "$state_dir"; do
		[ "$dir" != "$refused" ] || return 0
		[ "$real" != "$refused" ] || return 0
		[ "$real" != "$(realpath "$refused" 2>/dev/null)" ] || return 0
	done
	return 1
}

# prepare_volume_dir creates the volume directory with its marker and the directory of the
# volume id, the root of the volume.
prepare_volume_dir() {
	local entries
	[ ! -L "$volume_dir" ] || die "BAI_K8S_VOLUME_DIR is a symlink: $volume_dir"
	mkdir -p "$volume_dir"
	if unsafe_dir "$volume_dir"; then
		die "refusing BAI_K8S_VOLUME_DIR: $volume_dir"
	fi
	if [ ! -f "$volume_dir/$marker" ]; then
		entries=$(ls -A "$volume_dir") || die "cannot list BAI_K8S_VOLUME_DIR: $volume_dir"
		[ -z "$entries" ] || die "BAI_K8S_VOLUME_DIR is not empty and not created by this script: $volume_dir"
		touch "$volume_dir/$marker"
	fi
	mkdir -p "$state_dir" "$volume_dir/$volume_id"
	chmod 0777 "$volume_dir/$volume_id"
}

# wait_gpu_slice waits until the fake GPU driver has published the ResourceSlice of a device of
# the node of the value "kernel".
wait_gpu_slice() {
	local _ nodes
	for _ in $(seq 1 60); do
		nodes=$(kc get resourceslices -o jsonpath='{.items[?(@.spec.driver=="gpu.example.com")].spec.nodeName}')
		if [[ " $nodes " == *" $cluster-control-plane "* ]]; then
			return 0
		fi
		sleep 2
	done
	die "the fake GPU driver published no ResourceSlice of $cluster-control-plane"
}

# install_envoy_gateway applies the release manifest of Envoy Gateway, which holds the Gateway
# API CRDs, once its checksum is the pinned one.
install_envoy_gateway() {
	local file=$work/envoy-gateway.yaml sum
	curl -fsSL -o "$file" "https://github.com/envoyproxy/gateway/releases/download/$envoy_gateway_version/install.yaml"
	if command -v sha256sum >/dev/null 2>&1; then
		sum=$(sha256sum "$file")
	else
		sum=$(shasum -a 256 "$file")
	fi
	[ "${sum%% *}" = "$envoy_gateway_sha256" ] || die "the manifest of Envoy Gateway $envoy_gateway_version has an unexpected checksum"
	kc apply --server-side -f "$file"
	kc wait --for=condition=Available deployment/envoy-gateway -n envoy-gateway-system --timeout=300s
	kc apply -f "$manifests/local/envoy-gateway.yaml"
}

# install_metrics installs the store of the metrics and adds the metrics config to the Collector:
# its ConfigMap as a second --config, the Secret of the routes, which the Manager worker writes, as a
# third, and the address of the node, whose kubelet it reads.
install_metrics() {
	kc apply -f "$manifests/local/victoriametrics.yaml"
	kc apply -f "$manifests/local/otel-collector-metrics.yaml"
	kc patch daemonset otel-collector -n bai-logs --type=json -p '[
		{"op": "add", "path": "/spec/template/spec/containers/0/args/-", "value": "--config=/etc/otelcol-metrics/config.yaml"},
		{"op": "add", "path": "/spec/template/spec/containers/0/env/-", "value": {"name": "KUBE_NODE_IP", "valueFrom": {"fieldRef": {"fieldPath": "status.hostIP"}}}},
		{"op": "add", "path": "/spec/template/spec/containers/0/volumeMounts/-", "value": {"name": "metrics-config", "mountPath": "/etc/otelcol-metrics"}},
		{"op": "add", "path": "/spec/template/spec/volumes/-", "value": {"name": "metrics-config", "configMap": {"name": "otel-collector-metrics"}}},
		{"op": "add", "path": "/spec/template/spec/containers/0/args/-", "value": "--config=/etc/otelcol-metrics-routes/config.yaml"},
		{"op": "add", "path": "/spec/template/spec/containers/0/volumeMounts/-", "value": {"name": "metrics-routes", "mountPath": "/etc/otelcol-metrics-routes"}},
		{"op": "add", "path": "/spec/template/spec/volumes/-", "value": {"name": "metrics-routes", "secret": {"secretName": "otel-collector-metrics-routes"}}}
	]'
}

# install_node_metrics installs node-exporter and adds the config of the metrics of nodes to the
# Collector as a fourth --config, after those of install_metrics.
install_node_metrics() {
	kc apply -f "$manifests/local/node-exporter.yaml"
	kc apply -f "$manifests/local/otel-collector-node-metrics.yaml"
	kc patch daemonset otel-collector -n bai-logs --type=json -p '[
		{"op": "add", "path": "/spec/template/spec/containers/0/args/-", "value": "--config=/etc/otelcol-node-metrics/config.yaml"},
		{"op": "add", "path": "/spec/template/spec/containers/0/volumeMounts/-", "value": {"name": "node-metrics-config", "mountPath": "/etc/otelcol-node-metrics"}},
		{"op": "add", "path": "/spec/template/spec/volumes/-", "value": {"name": "node-metrics-config", "configMap": {"name": "otel-collector-node-metrics"}}}
	]'
}

up() {
	require docker
	require curl
	require kind
	require kubectl
	validate
	[[ -z $node_metrics || -n $metrics ]] || die "BAI_K8S_NODE_METRICS=1 needs BAI_K8S_METRICS=1"
	[[ -z $gpu_metrics || -n $metrics ]] || die "BAI_K8S_GPU_METRICS=1 needs BAI_K8S_METRICS=1"
	if cluster_exists; then
		die "cluster $cluster already exists; run $0 down first"
	fi
	prepare_volume_dir

	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	write_kind_config >"$work/kind.yaml"
	sed "s|__VOLUME_ID__|$volume_id|g" "$manifests/local/volume.yaml" >"$work/volume.yaml"

	kind create cluster --name "$cluster" --image "$node_image" --config "$work/kind.yaml" --kubeconfig "$kubeconfig" --wait 120s
	kc apply -f "$manifests/namespace.yaml"
	kc apply -f "$manifests/rbac.yaml"
	kc apply -f "$work/volume.yaml"
	kc wait --for=jsonpath='{.status.phase}'=Bound "pvc/bai-volume-$volume_id" -n "$namespace" --timeout=60s
	# With a worker node kind taints the control-plane, which is the node of the value "kernel".
	# The taint goes before the DRA driver, so that its DaemonSet runs on the node from the start.
	kc taint nodes "$cluster-control-plane" node-role.kubernetes.io/control-plane:NoSchedule-
	kc apply -f "$manifests/local/dra-example-driver.yaml"
	# Applied before the waits below, so that the images are pulled side by side.
	kc apply -f "$manifests/local/victorialogs.yaml"
	kc apply -f "$manifests/local/otel-collector.yaml"
	[ -z "$metrics" ] || install_metrics
	[ -z "$node_metrics" ] || install_node_metrics
	[ -z "$gpu_metrics" ] || kc apply -f "$manifests/local/dcgm-exporter.yaml"
	kc rollout status daemonset/dra-example-driver-kubeletplugin -n dra-example-driver --timeout=180s
	wait_gpu_slice
	install_envoy_gateway
	kc rollout status deployment/victorialogs -n bai-logs --timeout=180s
	kc rollout status daemonset/otel-collector -n bai-logs --timeout=180s
	[ -z "$metrics" ] || kc rollout status deployment/victoriametrics -n bai-metrics --timeout=180s
	[ -z "$node_metrics" ] || kc rollout status daemonset/node-exporter -n bai-metrics --timeout=180s
	[ -z "$gpu_metrics" ] || kc rollout status daemonset/dcgm-exporter -n bai-metrics --timeout=300s
	# After the DRA driver is up: NoSchedule does not evict its Pod on the node.
	kc taint nodes "$cluster-worker" backend.ai/node-pool=kernel-b:NoSchedule
	echo "cluster $cluster is up. Print the Manager worker settings with: $0 env"
}

# remove_volume_dir deletes the volume directory of the volume id, the marker and
# the directory itself. A file it does not know keeps the directory (rmdir fails).
remove_volume_dir() {
	local entry entries
	[ -d "$volume_dir" ] || return 0
	if [ ! -f "$volume_dir/$marker" ] || unsafe_dir "$volume_dir"; then
		echo "not deleting $volume_dir: no $marker marker or unsafe path" >&2
		return 0
	fi
	entry=$volume_dir/$volume_id
	if [ -d "$entry" ] && [ ! -L "$entry" ]; then
		rm -rf "$entry"
	fi
	entries=$(ls -A "$volume_dir") || die "cannot list $volume_dir"
	if [ "$entries" = "$marker" ]; then
		rm -f "$volume_dir/$marker"
		rmdir "$volume_dir"
	else
		echo "kept $volume_dir: it holds files this script did not create" >&2
	fi
}

proxy_binaries="storage-proxy-api storage-proxy-worker"
proxy_state="config.json component-token file-token-keys.json file-token-key worker-keys.json proxy-id worker-key env api.pid worker.pid api.log worker.log"

# proxy_pid_running returns 0 when the pid file names a live process of the binary of this
# script, so a recycled pid is never signalled.
proxy_pid_running() {
	local pid
	[ -f "$proxy_dir/$1.pid" ] || return 1
	pid=$(cat "$proxy_dir/$1.pid")
	[[ $pid =~ ^[0-9]+$ ]] || return 1
	ps -p "$pid" -o command= 2>/dev/null | grep -qF "$proxy_dir/bin/storage-proxy-$1"
}

proxy_stop_one() {
	local pid
	proxy_pid_running "$1" || return 0
	pid=$(cat "$proxy_dir/$1.pid")
	kill "$pid" || true
	for _ in $(seq 1 100); do
		kill -0 "$pid" 2>/dev/null || return 0
		sleep 0.1
	done
	die "the process $pid of the Storage Proxy $1 did not stop"
}

proxy_validate() {
	validate
	[[ $proxy_port =~ ^[0-9]+$ ]] || die "BAI_STORAGE_PROXY_PORT must be a number: $proxy_port"
	[[ $proxy_client_port =~ ^[0-9]+$ ]] || die "BAI_STORAGE_PROXY_CLIENT_PORT must be a number: $proxy_client_port"
	[[ $proxy_origin =~ ^https?://[A-Za-z0-9.-]+(:[0-9]+)?$ ]] || die "BAI_STORAGE_PROXY_ALLOWED_ORIGIN must be http(s)://host[:port]: $proxy_origin"
	[[ $volume_name =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || die "BAI_STORAGE_VOLUME_NAME must be a DNS label: $volume_name"
	[[ $data_gid =~ ^[0-9]+$ ]] || die "BAI_STORAGE_DATA_GID must be a number: $data_gid"
	[[ $volume_dir != *\"* && $proxy_dir != *\"* ]] || die "the volume and state directories must not contain a double quote"
}

proxy_up() {
	local repo_root id f
	require go
	require curl
	require uuidgen
	proxy_validate
	[ "$(id -u)" -ne 0 ] || die "run the Storage Proxy as a user other than root"
	if proxy_pid_running api || proxy_pid_running worker; then
		die "the Storage Proxy is already running; run $0 proxy-down first"
	fi
	prepare_volume_dir
	mkdir -p "$proxy_dir/bin"
	repo_root=$(cd "$script_dir/.." && pwd)
	for f in $proxy_binaries; do
		go -C "$repo_root" build -o "$proxy_dir/bin/$f" "./cmd/$f"
	done

	id=$(uuidgen | tr "[:upper:]" "[:lower:]")
	(
		umask 077
		echo "$id" >"$proxy_dir/proxy-id"
		head -c 24 /dev/urandom | base64 | tr -d '=+/\n' >"$proxy_dir/component-token"
		head -c 32 /dev/urandom | base64 | tr -d '\n' >"$proxy_dir/worker-key"
		printf '{"keys":[{"version":1,"key":"%s"}]}\n' "$(cat "$proxy_dir/worker-key")" >"$proxy_dir/worker-keys.json"
		head -c 32 /dev/urandom | base64 | tr -d '\n' >"$proxy_dir/file-token-key"
		printf '{"name":"%s","keys":{"%s":"%s"}}\n' "$proxy_name" "$file_token_kid" "$(cat "$proxy_dir/file-token-key")" >"$proxy_dir/file-token-keys.json"
		# The settings proxy-env prints, as the running Storage Proxy was started.
		{
			printf 'BAI_STORAGE_PROXY_API=%q\n' "http://127.0.0.1:$proxy_port"
			printf 'BAI_STORAGE_PROXY_ID=%q\n' "$id"
			printf 'BAI_STORAGE_PROXY_TOKEN=%q\n' "$(cat "$proxy_dir/component-token")"
			printf 'BAI_STORAGE_PROXY_WORKER_KEY_BASE64=%q\n' "$(cat "$proxy_dir/worker-key")"
			printf 'BAI_STORAGE_PROXY_UID=%q\n' "$(id -u)"
			printf 'BAI_STORAGE_PROXY_CLIENT_API=%q\n' "http://127.0.0.1:$proxy_client_port"
			printf 'BAI_STORAGE_PROXY_NAME=%q\n' "$proxy_name"
			printf 'BAI_STORAGE_PROXY_FILE_TOKEN_KID=%q\n' "$file_token_kid"
			printf 'BAI_STORAGE_PROXY_FILE_TOKEN_KEY_BASE64=%q\n' "$(cat "$proxy_dir/file-token-key")"
			printf 'BAI_STORAGE_VOLUME_NAME=%q\n' "$volume_name"
			printf 'BAI_STORAGE_VOLUME_ID=%q\n' "$volume_id"
			printf 'BAI_STORAGE_VOLUME_DIR=%q\n' "$volume_dir/$volume_id"
			printf 'BAI_STORAGE_DATA_GID=%q\n' "$data_gid"
		} >"$proxy_dir/env"
		cat >"$proxy_dir/config.json" <<EOF
{
  "storage_proxy_id": "$id",
  "volumes": [{"name": "$volume_name", "root": "$volume_dir/$volume_id"}],
  "api": {
    "listen_addr": "127.0.0.1:$proxy_port", "component_token_file": "$proxy_dir/component-token",
    "client_listen_addr": "127.0.0.1:$proxy_client_port", "file_token_key_file": "$proxy_dir/file-token-keys.json",
    "allowed_origins": ["$proxy_origin"]
  },
  "worker": {"data_gid": $data_gid, "key_set_file": "$proxy_dir/worker-keys.json", "scan_interval": "200ms", "upload_retention": "24h"}
}
EOF
	)
	# The worker starts first: it creates the management directories of the volume.
	BACKEND_AI_STORAGE_PROXY_CONFIG=$proxy_dir/config.json nohup "$proxy_dir/bin/storage-proxy-worker" >"$proxy_dir/worker.log" 2>&1 &
	echo $! >"$proxy_dir/worker.pid"
	BACKEND_AI_STORAGE_PROXY_CONFIG=$proxy_dir/config.json nohup "$proxy_dir/bin/storage-proxy-api" >"$proxy_dir/api.log" 2>&1 &
	echo $! >"$proxy_dir/api.pid"
	for _ in $(seq 1 100); do
		# Both processes are alive and have logged their start, so the server on the port is ours
		# and not another process that held the port.
		if proxy_pid_running api && proxy_pid_running worker &&
			grep -q "storage proxy api started" "$proxy_dir/api.log" &&
			grep -q "storage proxy worker started" "$proxy_dir/worker.log" &&
			curl -s -o /dev/null "http://127.0.0.1:$proxy_port/"; then
			echo "the Storage Proxy is up on 127.0.0.1:$proxy_port, volume $volume_name at $volume_dir/$volume_id. Print its settings with: $0 proxy-env"
			return 0
		fi
		sleep 0.1
	done
	tail -n 20 "$proxy_dir/api.log" "$proxy_dir/worker.log" >&2 || true
	proxy_down
	die "the Storage Proxy did not start"
}

proxy_down() {
	local f
	proxy_stop_one api
	proxy_stop_one worker
	for f in $proxy_binaries; do
		rm -f "$proxy_dir/bin/$f"
	done
	for f in $proxy_state; do
		rm -f "$proxy_dir/$f"
	done
	rmdir "$proxy_dir/bin" "$proxy_dir" 2>/dev/null || true
}

print_proxy_env() {
	[ -f "$proxy_dir/env" ] || die "the Storage Proxy is not up (no $proxy_dir/env)"
	cat "$proxy_dir/env"
}

down() {
	validate
	proxy_down
	require kind
	if cluster_exists; then
		kind delete cluster --name "$cluster" --kubeconfig "$kubeconfig"
	fi
	rm -f "$kubeconfig"
	remove_volume_dir
	rmdir "$state_dir" 2>/dev/null || true
	if [ "$volume_dir" = "$default_volume_dir" ]; then
		rmdir "$cache_root" 2>/dev/null || true
	fi
}

print_env() {
	require kubectl
	validate
	[ -f "$kubeconfig" ] || die "cluster $cluster is not up (no $kubeconfig)"
	local server ca token
	server=$(kc config view --minify -o jsonpath='{.clusters[0].cluster.server}')
	ca=$(kc config view --minify --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
	token=$(kc create token "$service_account" -n "$namespace" --duration "$token_ttl")
	echo "BAI_K8S_API_SERVER=$server"
	echo "BAI_K8S_CA_CERT_BASE64=$ca"
	echo "BAI_K8S_TOKEN=$token"
	if [ -f "$proxy_dir/env" ]; then
		print_proxy_env
	fi
}

[ "$#" -eq 1 ] || usage
case "$1" in
up) up ;;
down) down ;;
env) print_env ;;
proxy-up) proxy_up ;;
proxy-down)
	validate
	proxy_down
	;;
proxy-env)
	validate
	print_proxy_env
	;;
*) usage ;;
esac
