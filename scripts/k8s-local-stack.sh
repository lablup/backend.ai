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
#   smoke        run the vfolder and session flow, and the cuda.mem and cuda.device sessions on the fake
#                GPU, with curl and the token; exit non-zero on a failure
#   logs <name>  print a log: manager, worker
#
# `up` does, in order:
#   1. k8s-local.sh up and proxy-up, and the kernel image (busybox, `sleep infinity`) loaded into the cluster
#   2. the PostgreSQL container, `manager migrate up` and `manager seed apply` (the role presets)
#   3. the domain, policies and user `setup` (SQL: no command makes the first superadmin) and its token
#   4. the Manager, then through the API as `setup`: the domain default, the policies, the slot types,
#      the resource group, the project, the user admin@example.com (a superadmin) and the execution
#      environment of the cluster, and the image row of the kernel image and the storage volume (SQL:
#      no API registers them)
#   5. the worker key of the Storage Proxy (`worker storage-proxy-key put`) and the worker
#   6. `manager token issue` for admin@example.com
# A plain user cannot create a session yet: the image row made by SQL has no permission for it.
#
# Requires docker (or OrbStack), kind, kubectl, go, curl, jq, psql and uuidgen. Run from any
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
kernel_image=bai-local-kernel:1
namespace=bai-kernel
mount_path=/home/work/data
setup_email=setup@example.com
user_email=admin@example.com
api=http://127.0.0.1:$manager_port/api/v2
# The database user is the superuser of the container, which listens on 127.0.0.1 only.
db_password=bai-local
db_url="postgres://postgres:$db_password@127.0.0.1:$db_port/backend?sslmode=disable"

bin_dir=$stack_dir/bin
export BACKEND_AI_POSTGRES_URL=$db_url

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
	db_exists && die "the container $db_name exists; run $0 down first"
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

# build_kernel_image builds the kernel image, which keeps running without arguments, and loads it
# into the cluster.
build_kernel_image() {
	docker build -q -t "$kernel_image" - >/dev/null <<EOF
FROM $kernel_base
CMD ["sleep", "infinity"]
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
FROM domains d, resource_policies r, storage_policies s;
EOF
}

# issue_token prints a token of the user; the name is made unique.
issue_token() {
	"$bin_dir/manager" token issue --user "$1" --name "$2-$(date +%s)-$RANDOM" --expires 30d 2>/dev/null
}

# curl_api sends a request and keeps the body in $stack_dir/last.json; it prints the status.
# usage: curl_api <token> <method> <path> [json body]
curl_api() {
	local token=$1 method=$2 path=$3 body=${4:-}
	local args=(-sS -o "$stack_dir/last.json" -w '%{http_code}' -X "$method" -H "Authorization: Bearer $token")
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
	local token=$1 domain policy storage_policy group project user volume cred arch k8s_api k8s_ca
	local f
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	domain=$(call_api "$token" POST /domains 201 '{"name":"default"}' | id_of)
	policy=$(call_api "$token" POST /resource-policies 201 '{"name":"default","total_resource_slots":[],"default_for_unspecified":"unlimited"}' | id_of)
	storage_policy=$(call_api "$token" POST /storage-policies 201 '{"name":"default","permissions":["create","delete","mount_in_session"]}' | id_of)
	for f in '{"slot_name":"cpu","slot_type":"count"}' '{"slot_name":"mem","slot_type":"bytes"}'; do
		call_api "$token" POST /resource-slot-types 201 "$f" >/dev/null
	done
	group=$(call_api "$token" POST /resource-groups 201 '{"name":"default","is_default":true}' | id_of)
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
		--arg n "$namespace" --argjson gid "$BAI_STORAGE_DATA_GID" \
		'{name: "local", kind: "kubernetes", resource_group_id: $g, api_address: $a, ca_bundle: $ca, credential_id: $c, namespace: $n, node_pool_label: "backend.ai/node-pool=kernel", data_gid: $gid}')" >/dev/null

	arch=$(kc get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}')
	case $arch in
	amd64) arch=x86_64 ;;
	arm64) arch=aarch64 ;;
	esac
	# There is no API that registers an image yet: the row names the kernel image of the cluster.
	sql <<EOF
BEGIN;
SET LOCAL session_replication_role = replica;
INSERT INTO images (name, image, tag, registry, namespace_id, architecture, config_digest, size_bytes, type, labels)
VALUES ('$kernel_image', '$kernel_image', 'x', 'r', gen_random_uuid(), '$arch', repeat('a', 72), 1, 'COMPUTE', '{}');
COMMIT;
EOF
	{
		printf 'BAI_LOCAL_PROJECT_ID=%s\n' "$project"
		printf 'BAI_LOCAL_USER_ID=%s\n' "$user"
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
	[ ! -e "$stack_dir/up" ] || die "the stack is up; run $0 down first"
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
	start_one manager -listen "127.0.0.1:$manager_port"
	wait_started manager curl -s -o /dev/null "$api/domains"
	admin_token=$(issue_token "$setup_email" setup)
	configure "$admin_token"
	# The intervals are short, so a vfolder or a session does not wait a minute for the next ask.
	start_one worker -acquire-delay 50ms -poll-interval 1s -environments -environments-sync-interval 2s -environments-node-interval 2s \
		-storage-proxies-file "$stack_dir/storage-proxies.json" \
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
	if [ -d "$stack_dir" ]; then
		stop_one manager
		stop_one worker
	fi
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
	if db_exists; then
		echo "database: container $db_name"
	else
		echo "database: none"
	fi
	if kind get clusters 2>/dev/null | grep -qx "$cluster"; then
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

smoke() {
	local vfolder session dir pod file bad
	token=$(user_token)
	# shellcheck disable=SC1091
	. "$stack_dir/ids.env"
	# shellcheck disable=SC1091
	. "$stack_dir/k8s.env"
	require jq
	require curl

	bad=$(curl_api "bad-token" GET /sessions)
	[ "$bad" = 401 ] || smoke_fail "a wrong token got $bad, want 401"
	echo "wrong token: 401"

	vfolder=$(call_api "$token" POST /vfolders 201 "$(jq -n --arg p "$BAI_LOCAL_PROJECT_ID" --arg v "$BAI_STORAGE_VOLUME_ID" \
		'{name: "data", project_id: $p, storage_volume_id: $v, default_mount_permission: "read_write"}')" | id_of) || smoke_fail "create the vfolder"
	poll_until "the vfolder to be ready" 40 state_is "/vfolders/$vfolder" ready
	dir=$BAI_STORAGE_VOLUME_DIR/$(sql -c "SELECT relative_path FROM vfolders WHERE id = '$vfolder'")
	[ -d "$dir" ] || smoke_fail "the directory of the vfolder is not on the storage: $dir"
	echo "vfolder $vfolder: ready, directory $dir"

	session=$(call_api "$token" POST /sessions 201 "$(session_body writer "$vfolder")" | id_of) || smoke_fail "create the session"
	poll_until "the session to be running" 90 state_is "/sessions/$session" running
	echo "session $session: running"
	pod=$(kernel_pod "$session")
	kc exec -n "$namespace" "$pod" -c kernel -- sh -c "echo hello > $mount_path/hello.txt" || smoke_fail "write a file in the kernel"
	file=$dir/hello.txt
	poll_until "the file on the storage" 20 test -f "$file"
	[ "$(cat "$file")" = hello ] || smoke_fail "$file does not hold hello"
	echo "file written in the kernel is on the storage: $file"

	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the session"
	poll_until "the session to be terminated" 90 state_is "/sessions/$session" terminated
	echo "session $session: terminated"

	call_api "$token" POST "/vfolders/$vfolder/delete" 200 >/dev/null || smoke_fail "delete the vfolder"
	call_api "$token" POST "/vfolders/$vfolder/purge" 202 >/dev/null || smoke_fail "purge the vfolder"
	poll_until "the vfolder to be gone" 40 status_is "/vfolders/$vfolder" 404
	poll_until "the directory of the vfolder to be deleted" 40 test ! -e "$dir"
	echo "vfolder $vfolder: deleted and purged, directory removed"

	smoke_gpu_session gpu-mem cuda.mem 2147483648
	smoke_gpu_session gpu-device cuda.device 1
	echo "smoke: ok"
}

# smoke_gpu_session runs a session that asks for the slot on the fake DRA device of the cluster.
smoke_gpu_session() {
	local name=$1 slot=$2 quantity=$3 session
	session=$(call_api "$token" POST /sessions 201 "$(session_body "$name" "" "$slot" "$quantity")" | id_of) || smoke_fail "create the $slot session"
	poll_until "the $slot session to be running" 90 state_is "/sessions/$session" running
	echo "session $session ($slot=$quantity): running"
	call_api "$token" POST "/sessions/$session/terminate" 202 '{}' >/dev/null || smoke_fail "terminate the $slot session"
	poll_until "the $slot session to be terminated" 90 state_is "/sessions/$session" terminated
	echo "session $session: terminated"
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
