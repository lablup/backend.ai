#!/usr/bin/env bash
# Starts and stops a local Kubernetes cluster for the v2 Kubernetes runtime
# (BEP-1099). The cluster is a kind cluster of Kubernetes 1.37 with the Workload
# API and gang scheduling enabled. `up` installs the manifests of deploy/k8s/:
# the kernel namespace (Pod Security baseline), the ServiceAccount of the Manager
# worker, its Role and ClusterRole, and a ReadWriteMany volume
# (PV and PVC `bai-volume-<volume id>`) backed by a host directory.
#
# Subcommands:
#   up    create the cluster and install the manifests
#   down  delete the cluster and the host directory of the volume
#   env   print the kube API address, the CA certificate and a ServiceAccount token
#
# Requires docker (or OrbStack), kind and kubectl. Run from any directory.
#
# Kernel images: the cluster cannot pull a local image. Load it into the node
# before a session uses it:
#   kind load docker-image <image> --name bai-local
#
# Environment variables:
#   BAI_K8S_CLUSTER     cluster name (default bai-local)
#   BAI_K8S_NODE_IMAGE  kind node image (default kindest/node:v1.37.0)
#   BAI_K8S_VOLUME_ID   volume id of the PV and PVC (default 019b0000-0000-7000-8000-000000000001)
#   BAI_K8S_VOLUME_DIR  host directory that holds the volume roots; `down` deletes it,
#                       so it must be dedicated to this cluster
#                       (default ${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/volumes)
#   BAI_K8S_TOKEN_TTL   lifetime of the token `env` prints (default 1h)
#
# The kube credentials of `env` are printed to stdout only. Never commit them.
set -euo pipefail

cluster=${BAI_K8S_CLUSTER:-bai-local}
node_image=${BAI_K8S_NODE_IMAGE:-kindest/node:v1.37.0}
volume_id=${BAI_K8S_VOLUME_ID:-019b0000-0000-7000-8000-000000000001}
volume_dir=${BAI_K8S_VOLUME_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/volumes}
token_ttl=${BAI_K8S_TOKEN_TTL:-1h}
namespace=bai-kernel
service_account=bai-manager-worker

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
manifests=$script_dir/../deploy/k8s
context=kind-$cluster

usage() {
	echo "usage: $0 up|down|env" >&2
	exit 2
}

require() {
	command -v "$1" >/dev/null 2>&1 || {
		echo "$1 is required" >&2
		exit 1
	}
}

kc() {
	kubectl --context "$context" "$@"
}

cluster_exists() {
	kind get clusters 2>/dev/null | grep -qx "$cluster"
}

up() {
	require docker
	require kind
	require kubectl
	if cluster_exists; then
		echo "cluster $cluster already exists" >&2
		exit 1
	fi

	mkdir -p "$volume_dir/$volume_id"
	chmod 0777 "$volume_dir/$volume_id"

	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	sed "s|__HOST_DIR__|$volume_dir|" "$manifests/local/kind-cluster.yaml" >"$work/kind.yaml"
	sed "s|__VOLUME_ID__|$volume_id|g" "$manifests/local/volume.yaml" >"$work/volume.yaml"

	kind create cluster --name "$cluster" --image "$node_image" --config "$work/kind.yaml" --wait 120s
	kc apply -f "$manifests/namespace.yaml"
	kc apply -f "$manifests/rbac.yaml"
	kc apply -f "$work/volume.yaml"
	kc wait --for=jsonpath='{.status.phase}'=Bound "pvc/bai-volume-$volume_id" -n "$namespace" --timeout=60s
	echo "cluster $cluster is up. Print the Manager worker settings with: $0 env"
}

down() {
	require kind
	if cluster_exists; then
		kind delete cluster --name "$cluster"
	fi
	rm -rf "${volume_dir:?}"
	rmdir "$(dirname "$volume_dir")" 2>/dev/null || true
}

print_env() {
	require kubectl
	local server ca token
	server=$(kubectl config view --context "$context" --minify -o jsonpath='{.clusters[0].cluster.server}')
	ca=$(kubectl config view --context "$context" --minify --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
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
