#!/usr/bin/env bash
# Starts and stops the whole local v2 stack on the kind cluster of k8s-local.sh: the cluster and the
# Storage Proxy (k8s-local.sh up, proxy-up), a PostgreSQL container of its own, the v2 Manager and
# the Manager worker as background processes, and a user token. Sessions and vfolders are then
# called with curl and the token on the REST API of the Manager (<api>/api/v2). The main CLI
# (./bai) is not used.
#
# Subcommands:
#   up           bring everything up and print the API address and the token of the user
#   down         stop the processes, remove the container and its volume, the kernel image,
#                the Storage Proxy and the cluster, and delete the state directory
#   status       print what runs
#   env          print the API address and the user token as shell variables
#   token        issue another token to the user and print it
#   smoke        run the vfolder and session flow, the cuda.mem and cuda.device sessions on the fake
#                GPU, the batch sessions, the multi-kernel sessions and a deployment of two
#                replicas (scaled to one and terminated), with curl and the token; exit non-zero on
#                a failure
#   logs <name>  print a log: manager, worker
#
# `up` does, in order. Before it makes anything it checks that the cluster and the container do not
# exist and that the ports are free; `down` removes only a stack that `up` marked.
#   1. k8s-local.sh up and proxy-up, and the service account token of the cluster
#   2. the kernel image (busybox, `sleep infinity`) loaded into the cluster
#   3. the PostgreSQL container, `manager migrate up` and `manager seed apply` (the role presets)
#   4. the domain, policies and user `setup` (SQL: no command makes the first superadmin)
#   5. the worker key of the Storage Proxy (`worker storage-proxy-key put`)
#   6. the Manager, and its token for `setup`
#   7. through the API as `setup`: the domain default, the policies, the slot types, the resource
#      group, the project, the user admin@example.com (a superadmin), the credential and the
#      execution environment of the cluster, the container registry and its global namespace; by SQL
#      the storage volume and the image row of the kernel image (no API registers them)
#   8. the worker, and `manager token issue` for admin@example.com
# A plain user cannot create a session: the image row made by SQL has no node in the permission
# graph (the session answers image_create_forbidden), so the user is a superadmin. `smoke` checks the
# API calls of that user, not the permission paths of plain users.
#
# Requires docker (or OrbStack), kind, kubectl, go, curl, jq, psql and uuidgen. Two stacks at once
# need their own BAI_K8S_CLUSTER, BAI_LOCAL_MANAGER_PORT, BAI_LOCAL_DB_PORT and
# BAI_STORAGE_PROXY_PORT. Run from any
# directory; the files are in <state dir>/stack, <state dir> being the one of k8s-local.sh
# (${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/<cluster name>). The script does not touch
# halfstack or ~/.kube/config. Never commit the files of the state directory: they hold tokens.
#
# Environment variables (those of k8s-local.sh also apply):
#   BAI_LOCAL_DB_PORT        port of the PostgreSQL container on 127.0.0.1 (default 18432)
#   BAI_LOCAL_MANAGER_PORT   port of the Manager api on 127.0.0.1 (default 18091)
#   BAI_LOCAL_DB_IMAGE       image of the PostgreSQL container (default postgres:16.3-alpine)
#   BAI_LOCAL_KERNEL_BASE    base image of the kernel image the script builds and loads into the
#                            cluster; the image runs `sleep infinity` (default busybox:1.37)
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
db_image=${BAI_LOCAL_DB_IMAGE:-postgres:16.3-alpine}
kernel_base=${BAI_LOCAL_KERNEL_BASE:-busybox:1.37}

db_name=bai-local-db-$cluster
kernel_image=bai-local-kernel-$cluster:1
namespace=bai-kernel
# The driver and the DeviceClass of the fake GPU of k8s-local.sh. The execution environment names
# them; it is not the default GPU driver of the runtime.
gpu_driver=gpu.example.com
mount_path=/home/work/data
setup_email=setup@example.com
user_email=admin@example.com
api=http://127.0.0.1:$manager_port/api/v2
# The database user is the superuser of the container, which listens on 127.0.0.1 only.
db_password=bai-local
db_url="postgres://postgres:$db_password@127.0.0.1:$db_port/backend?sslmode=disable"

bin_dir=$stack_dir/bin
proxy_port=${BAI_STORAGE_PROXY_PORT:-6022}
export BACKEND_AI_POSTGRES_URL=$db_url
# migrate up connects to the listen URL when it is set.
export BACKEND_AI_POSTGRES_LISTEN_URL=$db_url

usage() {
	echo "usage: $0 up|down|status|env|token|smoke|logs <manager|worker>" >&2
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
	[[ $cluster =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || die "BAI_K8S_CLUSTER must be a DNS label: $cluster"
}

# pid_running returns 0 when the pid file names a live process of the binary of this stack, so a
# recycled pid is never signalled.
pid_running() {
	local pid
	[ -f "$stack_dir/$1.pid" ] || return 1
	pid=$(cat "$stack_dir/$1.pid")
	[[ $pid =~ ^[0-9]+$ ]] || return 1
	ps -p "$pid" -o command= 2>/dev/null | grep -qF "$bin_dir/$1"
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
	for port in "$manager_port" "$db_port" "$proxy_port"; do
		! port_in_use "$port" || die "the port $port is in use; set BAI_LOCAL_MANAGER_PORT, BAI_LOCAL_DB_PORT or BAI_STORAGE_PROXY_PORT"
	done
}

# start_one starts the binary in the background with its log and pid file.
start_one() {
	local name=$1
	shift
	nohup "$bin_dir/$name" "$@" >"$stack_dir/$name.log" 2>&1 &
	echo $! >"$stack_dir/$name.pid"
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

# build_kernel_image builds the kernel image and loads it into the cluster. The image stands for
# the kernel entrypoint (BEP-1090): it runs BACKENDAI_STARTUP_COMMAND when the Pod has one (a
# batch session) and keeps running otherwise.
build_kernel_image() {
	docker build -q -t "$kernel_image" --build-arg "BASE=$kernel_base" - >/dev/null <<'EOF'
ARG BASE
FROM ${BASE}
CMD ["sh", "-c", "if [ -n \"$BACKENDAI_STARTUP_COMMAND\" ]; then exec sh -c \"$BACKENDAI_STARTUP_COMMAND\"; fi; exec sleep infinity"]
EOF
	kind load docker-image "$kernel_image" --name "$cluster" >/dev/null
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

# configure makes the rows of the cluster and the Storage Proxy through the API and the database.
configure() {
	local token=$1 domain policy storage_policy group project user volume cred arch k8s_api k8s_ca registry namespace_id
	local f
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	domain=$(call_api "$token" POST /domains 201 '{"name":"default"}' | id_of)
	policy=$(call_api "$token" POST /resource-policies 201 '{"name":"default","total_resource_slots":[],"default_for_unspecified":"unlimited"}' | id_of)
	storage_policy=$(call_api "$token" POST /storage-policies 201 '{"name":"default","permissions":["create","delete","mount_in_session"]}' | id_of)
	for f in '{"slot_name":"cpu","slot_type":"count"}' '{"slot_name":"mem","slot_type":"bytes"}'; do
		call_api "$token" POST /resource-slot-types 201 "$f" >/dev/null
	done
	group=$(call_api "$token" POST /resource-groups 201 '{"name":"default","is_default":true,"network_driver":"kubernetes"}' | id_of)
	project=$(call_api "$token" POST /projects 201 "$(jq -n --arg d "$domain" '{domain_id: $d, name: "default"}')" | id_of)
	call_api "$token" POST /domain-resource-groups/link 200 "$(jq -n --arg d "$domain" --arg g "$group" '{domain_id: $d, resource_group_id: $g}')" >/dev/null
	call_api "$token" POST /project-resource-groups/link 200 "$(jq -n --arg p "$project" --arg g "$group" '{project_id: $p, resource_group_id: $g}')" >/dev/null
	user=$(call_api "$token" POST /users 201 "$(jq -n --arg d "$domain" --arg p "$project" --arg r "$policy" --arg e "$user_email" \
		--arg s "$storage_policy" \
		'{domain_id: $d, username: "admin", email: $e, password: "Passw0rd!x", role: "superadmin", project_ids: [$p], resource_policy_id: $r, storage_policy_id: $s}')" | id_of)
	call_api "$token" POST /user-resource-groups/link 200 "$(jq -n --arg u "$user" --arg g "$group" '{user_id: $u, resource_group_id: $g}')" >/dev/null

	# A service declares a volume; the row stands for the volume of the Storage Proxy. Its id names
	# the PVC of the cluster.
	volume=$BAI_STORAGE_VOLUME_ID
	sql -c "INSERT INTO storage_volumes (id, name) VALUES ('$volume', '$BAI_STORAGE_VOLUME_NAME')"

	cred=$(call_api "$token" POST /credentials 201 "$(jq -n --arg t "$BAI_K8S_TOKEN" '{name: "k8s", type: "token", secret: {token: $t}}')" | id_of)
	k8s_api=$BAI_K8S_API_SERVER
	k8s_ca=$(printf '%s' "$BAI_K8S_CA_CERT_BASE64" | base64 -d)
	call_api "$token" POST /execution-environments 201 "$(jq -n --arg g "$group" --arg a "$k8s_api" --arg ca "$k8s_ca" --arg c "$cred" \
		--arg n "$namespace" --argjson gid "$BAI_STORAGE_DATA_GID" --arg d "$gpu_driver" \
		'{name: "local", kind: "kubernetes", resource_group_id: $g, api_address: $a, ca_bundle: $ca, credential_id: $c, namespace: $n, node_pool_label: "backend.ai/node-pool=kernel", data_gid: $gid, gpu_driver: $d, gpu_device_class: $d}')" >/dev/null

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
	sql <<EOF
INSERT INTO images (name, image, tag, registry, namespace_id, architecture, config_digest, size_bytes, type, labels)
VALUES ('$kernel_image', '$kernel_image', 'x', 'bai-local', '$namespace_id', '$arch', repeat('a', 72), 1, 'COMPUTE', '{}');
EOF
	{
		printf 'BAI_LOCAL_PROJECT_ID=%s\n' "$project"
		printf 'BAI_LOCAL_USER_ID=%s\n' "$user"
		printf 'BAI_LOCAL_RESOURCE_GROUP_ID=%s\n' "$group"
		printf 'BAI_LOCAL_IMAGE_ID=%s\n' "$(sql -c "SELECT id FROM images WHERE name = '$kernel_image'")"
	} >"$stack_dir/ids.env"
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

up() {
	local admin_token user_token
	require docker
	require kind
	require kubectl
	require go
	require curl
	require jq
	require psql
	require uuidgen
	validate
	preflight
	mkdir -p "$state_dir"
	mkdir -p "$stack_dir"
	chmod 700 "$stack_dir"
	: >"$stack_dir/up"

	"$k8s_local" up
	"$k8s_local" proxy-up
	# The service account token of the cluster is the credential of the execution environment: keep
	# it valid for the days the stack runs.
	(umask 077 && BAI_K8S_TOKEN_TTL=${BAI_K8S_TOKEN_TTL:-720h} "$k8s_local" env >"$stack_dir/k8s.env")
	build_kernel_image
	start_db
	build_binaries
	"$bin_dir/manager" migrate up | tail -n 1
	bootstrap
	# The role presets give the users of a domain and a project their permissions when they are made.
	"$bin_dir/manager" seed apply "$repo_root/seeds/manager" >/dev/null
	write_worker_files

	# The Manager runs first, so the superadmin token can configure the rows through the API.
	start_one manager -listen "127.0.0.1:$manager_port" -shutdown-timeout 5s
	wait_started manager grep -q "manager started" "$stack_dir/manager.log"
	admin_token=$(issue_token "$setup_email" setup)
	configure "$admin_token"
	# The intervals are short, so a vfolder or a session does not wait a minute for the next ask.
	start_one worker -acquire-delay 50ms -poll-interval 1s -network-driver kubernetes -environments -environments-sync-interval 2s -environments-node-interval 2s \
		-shutdown-timeout 5s -storage-proxies-file "$stack_dir/storage-proxies.json" \
		-storage-proxy-key-encryption-file "$stack_dir/key-encryption.json"
	wait_started worker grep -q "worker started" "$stack_dir/worker.log"

	user_token=$(issue_token "$user_email" local)
	(umask 077 && printf '%s\n' "$user_token" >"$stack_dir/user.token")
	echo "the stack is up"
	echo "  api:   $api"
	echo "  user:  $user_email"
	echo "  token: $user_token"
	echo "  next:  $0 smoke   (or curl -H 'Authorization: Bearer <token>' $api/sessions)"
}

down() {
	validate
	require docker
	[ -e "$stack_dir/up" ] || die "no stack of this script for the cluster $cluster ($stack_dir/up): nothing is removed"
	stop_one manager
	stop_one worker
	if db_exists; then
		docker rm -f -v "$db_name" >/dev/null
	fi
	if docker image inspect "$kernel_image" >/dev/null 2>&1; then
		docker rmi "$kernel_image" >/dev/null
	fi
	"$k8s_local" down
	rm -rf "$stack_dir"
	rmdir "$state_dir" 2>/dev/null || true
	rmdir "$cache_root" 2>/dev/null || true
}

status() {
	validate
	local name
	for name in manager worker; do
		if pid_running "$name"; then
			echo "$name: running (pid $(cat "$stack_dir/$name.pid"))"
		else
			echo "$name: not running"
		fi
	done
	if db_running; then
		echo "database: container $db_name"
	else
		echo "database: none"
	fi
	if cluster_exists; then
		echo "cluster: $cluster"
	else
		echo "cluster: none"
	fi
}

user_token() {
	[ -f "$stack_dir/user.token" ] || die "the stack is not up (no $stack_dir/user.token)"
	cat "$stack_dir/user.token"
}

print_env() {
	printf 'BAI_LOCAL_API=%s\n' "$api"
	printf 'BAI_LOCAL_TOKEN=%s\n' "$(user_token)"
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

# smoke_cleanup ends what a failed run left: it terminates the sessions, then deletes and purges
# the vfolders. Errors are ignored.
smoke_cleanup() {
	local id
	for id in $smoke_deployments; do
		curl_api "$token" POST "/deployments/$id/terminate" '{}' >/dev/null || true
	done
	for id in $smoke_deployments; do
		poll_quiet 120 deployment_ended "$id" || true
	done
	for id in $smoke_sessions; do
		curl_api "$token" POST "/sessions/$id/terminate" '{}' >/dev/null || true
	done
	for id in $smoke_sessions; do
		poll_quiet 60 state_is "/sessions/$id" terminated || true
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

smoke() {
	local vfolder session dir pod file bad rel sfx
	token=$(user_token)
	# shellcheck disable=SC1091
	. "$stack_dir/ids.env"
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	require jq
	require curl
	require psql
	require kubectl
	sfx=$(date +%s)-$RANDOM
	trap smoke_cleanup EXIT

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

	smoke_gpu_session "gpu-mem-$sfx" cuda.mem 2147483648 2147483648
	smoke_gpu_session "gpu-device-$sfx" cuda.device 1 "$(to_bytes "$(device_memory)")"
	smoke_batch "batch-ok-$sfx" 0
	smoke_batch "batch-fail-$sfx" 3
	smoke_environment_settings
	smoke_cluster "cluster-$sfx" size
	smoke_cluster "groups-$sfx" groups
	smoke_deployment "deploy-$sfx"
	echo "smoke: ok (the API calls are those of the stack user; the permission paths of plain users are not checked)"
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
# claims, the PodGroup and the environ Secrets. It prints nothing when everything is gone.
left_of() {
	local session=$1 kernel
	shift
	kc get pods,jobs,resourceclaims,podgroups -n "$namespace" -l "backend.ai/session-id=$session" -o name 2>/dev/null || true
	kc get podgroups -n "$namespace" -o name 2>/dev/null | grep -F "/$session" || true
	for kernel in "$@"; do
		kc get secret "env-$kernel" -n "$namespace" -o name 2>/dev/null || true
	done
}

nothing_left_of() {
	[ -z "$(left_of "$@")" ]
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
	poll_until "the Job, the Pod, the claim and the Secret of $session to be gone" 60 nothing_left_of "$session" "$kernel"
	echo "batch session $session: exit code $code, result $result, one Pod, nothing left"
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
# the termination of the deployment ends the session that is left, and no Pod remains.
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
	[ "$(sql -c "SELECT count(*) FROM networks WHERE id = '$1'")" = 0 ] && ! kc get service "n-$1" -n "$namespace" >/dev/null 2>&1
}

[ "$#" -ge 1 ] || usage
case "$1" in
up) up ;;
down) down ;;
status) status ;;
env) print_env ;;
token) new_token ;;
smoke) smoke ;;
logs)
	[ "$#" -eq 2 ] || usage
	case "$2" in
	manager | worker) cat "$stack_dir/$2.log" ;;
	*) usage ;;
	esac
	;;
*) usage ;;
esac
