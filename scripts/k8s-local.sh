#!/usr/bin/env bash
# Starts and stops a local Kubernetes cluster for the v2 Kubernetes runtime
# (BEP-1099). The cluster is a kind cluster of Kubernetes 1.37 with the Workload API
# and gang scheduling (PodGroup) enabled. `up` installs the manifests of deploy/k8s/:
# the kernel namespace (Pod Security baseline), the ServiceAccount of the Manager
# worker, its Role and ClusterRole, and a ReadWriteMany volume
# (PV and PVC `bai-volume-<volume id>`) backed by a host directory.
#
# Subcommands:
#   up    create the cluster and install the manifests
#   down  delete the cluster, its kubeconfig and the host directory of the volume
#   env   print the kube API address, the CA certificate and a ServiceAccount token
#
# `env` prints the values of the Kubernetes runtime config of the Manager worker
# (API address, CA certificate, token). The output goes to stdout only; never commit it.
#
# Requires docker (or OrbStack), kind and kubectl. Run from any directory.
#
# The script does not touch ~/.kube/config. It uses its own kubeconfig file,
# <state dir>/kubeconfig. For manual kubectl use:
#   export KUBECONFIG=${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/<cluster name>/kubeconfig
#
# Kernel images: the cluster cannot pull a local image. Load it into the node
# before a session uses it:
#   kind load docker-image <image> --name bai-local
#
# Environment variables:
#   BAI_K8S_CLUSTER     cluster name (default bai-local)
#   BAI_K8S_NODE_IMAGE  kind node image (default kindest/node:v1.37.0)
#   BAI_K8S_VOLUME_ID   UUID of the PV and PVC; it must match the storage volume
#                       registered in the Manager (default 019b0000-0000-7000-8000-000000000001)
#   BAI_K8S_VOLUME_DIR  absolute host directory of the volume roots
#                       (default <state dir>/volumes, <state dir> is
#                       ${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/<cluster name>).
#                       `up` marks it with the file .bai-local-k8s; `down` deletes
#                       only a directory with that marker.
#   BAI_K8S_TOKEN_TTL   lifetime of the token `env` prints (default 1h)
set -euo pipefail

cluster=${BAI_K8S_CLUSTER:-bai-local}
node_image=${BAI_K8S_NODE_IMAGE:-kindest/node:v1.37.0}
volume_id=${BAI_K8S_VOLUME_ID:-019b0000-0000-7000-8000-000000000001}
token_ttl=${BAI_K8S_TOKEN_TTL:-1h}
namespace=bai-kernel
service_account=bai-manager-worker
marker=.bai-local-k8s

cache_root=${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s
state_dir=$cache_root/$cluster
kubeconfig=$state_dir/kubeconfig
default_volume_dir=$state_dir/volumes
volume_dir=${BAI_K8S_VOLUME_DIR:-$default_volume_dir}

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
manifests=$script_dir/../deploy/k8s

usage() {
	echo "usage: $0 up|down|env" >&2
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
	[[ $cluster =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || die "BAI_K8S_CLUSTER must be a DNS label: $cluster"
	[[ $volume_id =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] || die "BAI_K8S_VOLUME_ID must be a lowercase UUID: $volume_id"
	[[ $volume_dir == /* ]] || die "BAI_K8S_VOLUME_DIR must be an absolute path: $volume_dir"
	[[ $volume_dir != *[\|\&\\]* ]] || die "BAI_K8S_VOLUME_DIR must not contain | & or backslash: $volume_dir"
}

# unsafe_dir returns 0 when the directory must never be deleted.
unsafe_dir() {
	local real home_real
	real=$(realpath "$1")
	home_real=$(realpath "$HOME")
	[ "$real" = / ] || [ "$real" = "$home_real" ] || [ "$1" = / ] || [ "$1" = "$HOME" ]
}

up() {
	require docker
	require kind
	require kubectl
	validate
	if cluster_exists; then
		die "cluster $cluster already exists"
	fi
	if unsafe_dir "$volume_dir"; then
		die "refusing BAI_K8S_VOLUME_DIR: $volume_dir"
	fi

	mkdir -p "$state_dir" "$volume_dir/$volume_id"
	touch "$volume_dir/$marker"
	chmod 0777 "$volume_dir/$volume_id"

	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	sed "s|__HOST_DIR__|$volume_dir|" "$manifests/local/kind-cluster.yaml" >"$work/kind.yaml"
	sed "s|__VOLUME_ID__|$volume_id|g" "$manifests/local/volume.yaml" >"$work/volume.yaml"

	kind create cluster --name "$cluster" --image "$node_image" --config "$work/kind.yaml" --kubeconfig "$kubeconfig" --wait 120s
	kc apply -f "$manifests/namespace.yaml"
	kc apply -f "$manifests/rbac.yaml"
	kc apply -f "$work/volume.yaml"
	kc wait --for=jsonpath='{.status.phase}'=Bound "pvc/bai-volume-$volume_id" -n "$namespace" --timeout=60s
	echo "cluster $cluster is up. Print the Manager worker settings with: $0 env"
}

down() {
	require kind
	if cluster_exists; then
		kind delete cluster --name "$cluster" --kubeconfig "$kubeconfig"
	fi
	rm -f "$kubeconfig"
	if [ -d "$volume_dir" ] && [ -f "$volume_dir/$marker" ] && [[ $volume_dir == /* ]] && ! unsafe_dir "$volume_dir"; then
		rm -rf "$volume_dir"
	elif [ -d "$volume_dir" ]; then
		echo "not deleting $volume_dir: no $marker marker or unsafe path" >&2
	fi
	if [ "$volume_dir" = "$default_volume_dir" ]; then
		rmdir "$state_dir" "$cache_root" 2>/dev/null || true
	fi
}

print_env() {
	require kubectl
	[ -f "$kubeconfig" ] || die "cluster $cluster is not up (no $kubeconfig)"
	local server ca token
	server=$(kc config view --minify -o jsonpath='{.clusters[0].cluster.server}')
	ca=$(kc config view --minify --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
	token=$(kc create token "$service_account" -n "$namespace" --duration "$token_ttl")
	echo "BAI_K8S_API_SERVER=$server"
	echo "BAI_K8S_CA_CERT_BASE64=$ca"
	echo "BAI_K8S_TOKEN=$token"
}

[ "$#" -eq 1 ] || usage
case "$1" in
up) up ;;
down) down ;;
env) print_env ;;
*) usage ;;
esac
