#!/usr/bin/env bash
# Starts and stops the local verification environment of the v2 login methods (BEP-1101):
# Keycloak with two realms (OIDC, OAuth2), OpenLDAP (StartTLS) and a webhook stub. The files
# are in deploy/auth/local/. The compose project is bai-auth-local, separate from halfstack,
# and every port listens on 127.0.0.1 only.
#
# Subcommands:
#   up    build the webhook stub, make the LDAP certificate, start the containers and wait
#         until both realms, LDAP StartTLS and the webhook answer
#   down  remove the containers and volumes of the project and the state directory
#   logs <service>          show the log of keycloak, ldap or webhook
#   exec <service> <cmd...> run a command in a container
#   env   print the values to register the instances: issuer, client id and secret of each
#         realm, the OAuth2 endpoints, the LDAP address, bind DN and CA file, the webhook
#         address and secret. The output goes to stdout only; never commit it.
#
# Requires docker (or OrbStack) with the compose plugin, go, openssl and curl. Run from any
# directory. The first `up` pulls the images (Keycloak, the amd64 image of OpenLDAP, alpine).
#
# Test users:
#   Keycloak realm bai-a   alice / alice-pass, bob / bob-pass      (client bai-a, secret a-client-secret;
#                                                                   OAuth2 client bai-a-oauth2, secret a-oauth2-secret)
#   Keycloak realm bai-b   carol / carol-pass, dave / dave-pass    (client bai-b, secret b-client-secret)
#   Keycloak admin         admin / admin (master realm)
#   LDAP (ou=people)       lara / lara-pass, liam / liam-pass      (bind DN cn=admin,dc=example,dc=org;
#                                                                   a plain bind without StartTLS is refused)
#   Webhook stub           ok-user (password stub-pass): authenticated with a subject and profile
#                          deny-user: 403 rejected          down-user: 503 unavailable
#                          slow-user: authenticated after 30s (the timeout case)
#                          input-user: input_required for the field otp; with input otp=123456 authenticated
#                          a wrong password or an unknown user: 401 invalid credentials
#   The webhook request and response fields and the headers X-Timestamp (unix seconds) and
#   X-Signature: sha256=<hex HMAC-SHA256 of "<timestamp>.<body>"> are a temporary contract of
#   tools/webhookstub; the Manager webhook kind defines the real one. The stub refuses a
#   timestamp more than 5 minutes from its clock.
#
# Keycloak clients: the redirect URI is $BAI_AUTH_REDIRECT_BASE/api/* (Keycloak does not match a
# wildcard port); the realms use the response_mode the relying party sends, `form_post`
# included. `up` renders the backchannel logout URL of each client as
# $BAI_AUTH_MANAGER_URL/api/v2/auth/redirect/<slug>/backchannel-logout with slug a or b. The
# Manager must listen on an address the Keycloak container reaches through
# host.docker.internal: on Linux that is the host-gateway address, not only 127.0.0.1.
#
# Recheck (Refresher) checks, from the repository root:
#   Keycloak: disable a user, then log in again or run the recheck.
#     K='scripts/auth-local.sh exec keycloak /opt/keycloak/bin/kcadm.sh'
#     $K config credentials --server http://localhost:8080 --realm master --user admin --password admin
#     ID=$($K get users -r bai-a -q username=alice --fields id --format csv --noquotes)
#     $K update "users/$ID" -r bai-a -s enabled=false     (enabled=true restores it)
#   LDAP: delete an entry or change its password.
#     scripts/auth-local.sh exec ldap ldapdelete -x -ZZ -H ldap://localhost \
#       -D cn=admin,dc=example,dc=org -w admin-pass uid=lara,ou=people,dc=example,dc=org
#   (`env LDAPTLS_CACERT=/container/service/slapd/assets/certs/ldap.crt` before ldapdelete
#   sets the CA in the container; `ldappasswd` changes a password the same way)
#
# Running `up` again keeps the containers and recreates only a changed one: ldap when `up`
# made a new certificate (and resets the LDAP data when deploy/auth/local/ldap/users.ldif
# changed, because OpenLDAP loads it only into an empty database), keycloak when a rendered realm file changed (Keycloak keeps its state
# in an H2 database inside the container, and `--import-realm` skips a realm that exists).
#
# Environment variables:
#   BAI_AUTH_KEYCLOAK_PORT        Keycloak port (default 18180)
#   BAI_AUTH_LDAP_PORT            LDAP port (default 18389)
#   BAI_AUTH_WEBHOOK_PORT         webhook stub port (default 18190)
#   BAI_AUTH_LDAP_ADMIN_PASSWORD  LDAP admin password (default admin-pass)
#   BAI_AUTH_WEBHOOK_SECRET       HMAC secret of the webhook stub (default webhook-secret)
#   BAI_AUTH_REDIRECT_BASE        (http(s) address only, a trailing / is removed) address of the Manager API the browser sees, the base of the
#                                 redirect URIs of the clients (default http://127.0.0.1:8091)
#   BAI_AUTH_MANAGER_URL          Manager address the Keycloak container calls for the
#                                 backchannel logout (default http://host.docker.internal:8091)
#   BAI_AUTH_STATE_DIR            certificate, binary and realm directory
#                                 (default ${XDG_CACHE_HOME:-$HOME/.cache}/bai-auth-local).
#                                 `up` marks a new or empty directory with the file
#                                 .bai-auth-local and refuses any other directory. `down`
#                                 deletes only the files `up` made, the marker and the empty
#                                 directories. `/`, $HOME and symlinks are refused.
#   BAI_AUTH_WAIT_SECONDS         how long `up` waits for readiness (default 240)

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COMPOSE_FILE="$ROOT/deploy/auth/local/compose.yaml"

export BAI_AUTH_KEYCLOAK_PORT="${BAI_AUTH_KEYCLOAK_PORT:-18180}"
export BAI_AUTH_LDAP_PORT="${BAI_AUTH_LDAP_PORT:-18389}"
export BAI_AUTH_WEBHOOK_PORT="${BAI_AUTH_WEBHOOK_PORT:-18190}"
export BAI_AUTH_LDAP_ADMIN_PASSWORD="${BAI_AUTH_LDAP_ADMIN_PASSWORD:-admin-pass}"
export BAI_AUTH_WEBHOOK_SECRET="${BAI_AUTH_WEBHOOK_SECRET:-webhook-secret}"
export BAI_AUTH_STATE_DIR="${BAI_AUTH_STATE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/bai-auth-local}"
if [ "$BAI_AUTH_STATE_DIR" != / ]; then
  BAI_AUTH_STATE_DIR="${BAI_AUTH_STATE_DIR%/}"
fi
MANAGER_URL="${BAI_AUTH_MANAGER_URL:-http://host.docker.internal:8091}"
MANAGER_URL="${MANAGER_URL%/}"
RECREATE=()
MARKER=.bai-auth-local
URL_RE='^https?://[A-Za-z0-9.:_-]+(/[A-Za-z0-9._/-]*)?$'
REDIRECT_BASE="${BAI_AUTH_REDIRECT_BASE:-http://127.0.0.1:8091}"
REDIRECT_BASE="${REDIRECT_BASE%/}"
WAIT_SECONDS="${BAI_AUTH_WAIT_SECONDS:-240}"
LDAP_BIND_DN="cn=admin,dc=example,dc=org"
KEYCLOAK="http://127.0.0.1:${BAI_AUTH_KEYCLOAK_PORT}"
WEBHOOK="http://127.0.0.1:${BAI_AUTH_WEBHOOK_PORT}"

validate_config() {
  local name value
  for name in BAI_AUTH_REDIRECT_BASE BAI_AUTH_MANAGER_URL; do
    value="${!name:-}"
    if [ -n "$value" ] && ! [[ "$value" =~ $URL_RE ]]; then
      echo "auth-local: $name must match $URL_RE: $value" >&2
      exit 1
    fi
  done
  case "$BAI_AUTH_STATE_DIR" in
    /*) ;;
    *) echo "auth-local: BAI_AUTH_STATE_DIR must be an absolute path: '$BAI_AUTH_STATE_DIR'" >&2; exit 1 ;;
  esac
  case "/$BAI_AUTH_STATE_DIR/" in
    */../*) echo "auth-local: BAI_AUTH_STATE_DIR must not contain '..': $BAI_AUTH_STATE_DIR" >&2; exit 1 ;;
    *) ;;
  esac
}

# add_recreate queues a service for `up -d --force-recreate` when its container exists.
add_recreate() {
  if [ -n "$(compose ps -aq "$1")" ]; then
    RECREATE=("${RECREATE[@]+"${RECREATE[@]}"}" "$1")
  fi
}

compose() {
  docker compose -p bai-auth-local -f "$COMPOSE_FILE" "$@"
}

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "auth-local: $1 is required" >&2; exit 1; }
}

need_compose() {
  docker compose version >/dev/null 2>&1 || { echo "auth-local: the docker compose plugin is required" >&2; exit 1; }
}

unsafe_dir() {
  local dir="$1" refused
  [ -n "$dir" ] && [ ! -L "$dir" ] || return 0
  for refused in / "$HOME" "$(dirname "$HOME")"; do
    [ "$dir" != "$refused" ] || return 0
  done
  return 1
}

prepare_state_dir() {
  local dir="$BAI_AUTH_STATE_DIR"
  if unsafe_dir "$dir"; then
    echo "auth-local: refusing the state directory $dir" >&2
    exit 1
  fi
  mkdir -p "$dir"
  if [ ! -f "$dir/$MARKER" ]; then
    if [ -n "$(ls -A "$dir")" ]; then
      echo "auth-local: $dir is not empty and has no $MARKER marker" >&2
      exit 1
    fi
    touch "$dir/$MARKER"
  fi
}

render_realms() {
  local dir="$BAI_AUTH_STATE_DIR/realms" file
  mkdir -p "$dir"
  for file in "$ROOT"/deploy/auth/local/keycloak/realm-*.json; do
    sed -e "s#__MANAGER_URL__#${MANAGER_URL}#g" -e "s#__REDIRECT_BASE__#${REDIRECT_BASE}#g" "$file" >"$dir/new.json"
    if [ -f "$dir/$(basename "$file")" ] && ! cmp -s "$dir/new.json" "$dir/$(basename "$file")"; then
      add_recreate keycloak
    fi
    mv "$dir/new.json" "$dir/$(basename "$file")"
  done
}

# reset_ldap_data removes the LDAP container and volumes when users.ldif changed: OpenLDAP
# loads the bootstrap LDIF only into an empty database.
reset_ldap_data() {
  local sum_file="$BAI_AUTH_STATE_DIR/ldap.ldif.cksum" sum
  sum="$(cksum <"$ROOT/deploy/auth/local/ldap/users.ldif")"
  if [ -f "$sum_file" ] && [ "$(cat "$sum_file")" != "$sum" ]; then
    echo "users.ldif changed: recreating the LDAP data"
    compose rm -s -f -v ldap
    docker volume rm -f bai-auth-local_ldap-data bai-auth-local_ldap-config >/dev/null
  fi
  echo "$sum" >"$sum_file"
}

build_stub() {
  local arch
  arch="$(docker info --format '{{.Architecture}}')"
  case "$arch" in
    aarch64|arm64) arch=arm64 ;;
    x86_64|amd64) arch=amd64 ;;
    *) echo "auth-local: unsupported docker architecture $arch" >&2; exit 1 ;;
  esac
  mkdir -p "$BAI_AUTH_STATE_DIR/bin"
  local bin="$BAI_AUTH_STATE_DIR/bin/webhookstub"
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go -C "$ROOT" build -trimpath -o "$bin.new" ./tools/webhookstub
  if [ -f "$bin" ] && ! cmp -s "$bin.new" "$bin"; then
    add_recreate webhook
  fi
  mv "$bin.new" "$bin"
}

make_certs() {
  local dir="$BAI_AUTH_STATE_DIR/certs"
  mkdir -p "$dir"
  if [ ! -f "$dir/ldap.crt" ] || ! openssl x509 -checkend 86400 -noout -in "$dir/ldap.crt" >/dev/null; then
    openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=localhost" \
      -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" \
      -keyout "$dir/ldap.key" -out "$dir/ldap.crt" 2>/dev/null
    add_recreate ldap
  fi
  cp "$ROOT/deploy/auth/local/ldap/dhparam.pem" "$dir/dhparam.pem"
  # The OpenLDAP container user reads the key through the bind mount, so it is world-readable.
  # It is a test key for 127.0.0.1 only and `down` deletes it.
  chmod 644 "$dir"/ldap.key "$dir"/ldap.crt "$dir"/dhparam.pem
}

wait_for() {
  local name="$1"
  shift
  local deadline=$((SECONDS + WAIT_SECONDS))
  until "$@" >/dev/null 2>&1; do
    if [ "$SECONDS" -ge "$deadline" ]; then
      echo "auth-local: $name did not become ready in ${WAIT_SECONDS}s (scripts/auth-local.sh logs keycloak|ldap|webhook)" >&2
      exit 1
    fi
    sleep 2
  done
  echo "ready: $name"
}

ldap_starttls_bind() {
  local out
  out="$(compose exec -T -e LDAPTLS_CACERT=/container/service/slapd/assets/certs/ldap.crt ldap \
    ldapsearch -x -ZZ -o nettimeout=5 -H ldap://localhost -D "$LDAP_BIND_DN" -w "$BAI_AUTH_LDAP_ADMIN_PASSWORD" \
    -b "uid=lara,ou=people,dc=example,dc=org" -s base entryUUID </dev/null)"
  grep -q '^entryUUID:' <<<"$out"
}

ldap_plain_refused() {
  ! compose exec -T ldap ldapwhoami -x -o nettimeout=5 -H ldap://localhost -D "$LDAP_BIND_DN" \
    -w "$BAI_AUTH_LDAP_ADMIN_PASSWORD" </dev/null >/dev/null 2>&1
}

webhook_ok() {
  local body sig
  body='{"apiVersion":"v1","username":"ok-user","password":"stub-pass"}'
  sig="sha256=$(printf '%s' "$body" | openssl dgst -sha256 -hmac "$BAI_AUTH_WEBHOOK_SECRET" | awk '{print $NF}')"
  curl -fsS --max-time 5 -H "X-Signature: $sig" -d "$body" "$WEBHOOK/authenticate"
}

cmd_up() {
  need docker; need go; need openssl; need curl; need_compose
  validate_config
  prepare_state_dir
  reset_ldap_data
  make_certs
  render_realms
  build_stub
  if [ "${#RECREATE[@]}" -gt 0 ]; then
    compose up -d --force-recreate --no-deps "${RECREATE[@]}"
  fi
  compose up -d
  wait_for "keycloak realm bai-a" curl -fsS --max-time 5 "$KEYCLOAK/realms/bai-a/.well-known/openid-configuration"
  wait_for "keycloak realm bai-b" curl -fsS --max-time 5 "$KEYCLOAK/realms/bai-b/.well-known/openid-configuration"
  wait_for "ldap starttls" ldap_starttls_bind
  wait_for "ldap plain bind refused" ldap_plain_refused
  wait_for "webhook" webhook_ok
}

cmd_down() {
  need docker; need_compose
  compose down -v --remove-orphans
  local dir="$BAI_AUTH_STATE_DIR" file
  if [ ! -f "$dir/$MARKER" ] || unsafe_dir "$dir"; then
    echo "auth-local: not deleting $dir: no $MARKER marker or unsafe path" >&2
    return 0
  fi
  for file in bin/webhookstub bin/webhookstub.new certs/ldap.crt certs/ldap.key certs/dhparam.pem realms/realm-bai-a.json realms/realm-bai-b.json ldap.ldif.cksum; do
    rm -f "${dir:?}/$file"
  done
  rmdir "$dir/bin" "$dir/certs" "$dir/realms" 2>/dev/null || true
  rm -f "${dir:?}/$MARKER"
  rmdir "$dir" 2>/dev/null || true
}

cmd_logs() {
  need docker; need_compose
  compose logs "$@"
}

cmd_exec() {
  need docker; need_compose
  compose exec "$@"
}

cmd_env() {
  cat <<ENV
# Keycloak realm bai-a: OIDC instance (slug a)
BAI_AUTH_OIDC_A_ISSUER='$KEYCLOAK/realms/bai-a'
BAI_AUTH_OIDC_A_CLIENT_ID='bai-a'
BAI_AUTH_OIDC_A_CLIENT_SECRET='a-client-secret'
# Keycloak realm bai-b: OIDC instance (slug b)
BAI_AUTH_OIDC_B_ISSUER='$KEYCLOAK/realms/bai-b'
BAI_AUTH_OIDC_B_CLIENT_ID='bai-b'
BAI_AUTH_OIDC_B_CLIENT_SECRET='b-client-secret'
# OAuth2 instance on realm bai-a
BAI_AUTH_OAUTH2_CLIENT_ID='bai-a-oauth2'
BAI_AUTH_OAUTH2_CLIENT_SECRET='a-oauth2-secret'
BAI_AUTH_OAUTH2_AUTHORIZATION_URL='$KEYCLOAK/realms/bai-a/protocol/openid-connect/auth'
BAI_AUTH_OAUTH2_TOKEN_URL='$KEYCLOAK/realms/bai-a/protocol/openid-connect/token'
BAI_AUTH_OAUTH2_USERINFO_URL='$KEYCLOAK/realms/bai-a/protocol/openid-connect/userinfo'
# LDAP (StartTLS on the same port)
BAI_AUTH_LDAP_URL='ldap://127.0.0.1:${BAI_AUTH_LDAP_PORT}'
BAI_AUTH_LDAP_BIND_DN='$LDAP_BIND_DN'
BAI_AUTH_LDAP_BIND_PASSWORD='$BAI_AUTH_LDAP_ADMIN_PASSWORD'
BAI_AUTH_LDAP_BASE_DN='ou=people,dc=example,dc=org'
BAI_AUTH_LDAP_USER_FILTER='(uid=%s)'
BAI_AUTH_LDAP_SUBJECT_ATTRIBUTE='entryUUID'
BAI_AUTH_LDAP_CA_FILE='$BAI_AUTH_STATE_DIR/certs/ldap.crt'
# Webhook stub
BAI_AUTH_WEBHOOK_URL='$WEBHOOK/authenticate'
BAI_AUTH_WEBHOOK_SECRET='$BAI_AUTH_WEBHOOK_SECRET'
ENV
}

case "${1:-}" in
  up) cmd_up ;;
  down) cmd_down ;;
  env) cmd_env ;;
  logs) shift; cmd_logs "$@" ;;
  exec) shift; cmd_exec "$@" ;;
  *) echo "usage: auth-local.sh up|down|env|logs|exec" >&2; exit 2 ;;
esac
