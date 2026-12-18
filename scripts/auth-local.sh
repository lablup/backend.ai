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
#   env   print the values to register the instances: issuer, client id and secret of each
#         realm, the OAuth2 endpoints, the LDAP address, bind DN and CA file, the webhook
#         address and secret. The output goes to stdout only; never commit it.
#
# Requires docker (or OrbStack) with compose, go, openssl and curl. Run from any directory.
# The first `up` pulls the images (Keycloak, the amd64 image of OpenLDAP, alpine).
#
# Test users:
#   Keycloak realm bai-a   alice / alice-pass, bob / bob-pass      (client bai-a, secret a-client-secret;
#                                                                   OAuth2 client bai-a-oauth2, secret a-oauth2-secret)
#   Keycloak realm bai-b   carol / carol-pass, dave / dave-pass    (client bai-b, secret b-client-secret)
#   Keycloak admin         admin / admin (master realm)
#   LDAP (ou=people)       lara / lara-pass, liam / liam-pass      (bind DN cn=admin,dc=example,dc=org)
#   Webhook stub           ok-user (password stub-pass): authenticated with a subject and profile
#                          deny-user: 403 rejected          down-user: 503 unavailable
#                          input-user: input_required for the field otp; with input otp=123456 authenticated
#
# The backchannel logout URL of the Keycloak clients is
# http://host.docker.internal:8091/v2/auth/redirect/<slug>/backchannel-logout with slug a or b;
# the redirect URIs allow any port of 127.0.0.1 and localhost.
#
# Environment variables:
#   BAI_AUTH_KEYCLOAK_PORT        Keycloak port (default 18180)
#   BAI_AUTH_LDAP_PORT            LDAP port (default 18389)
#   BAI_AUTH_WEBHOOK_PORT         webhook stub port (default 18190)
#   BAI_AUTH_LDAP_ADMIN_PASSWORD  LDAP admin password (default admin-pass)
#   BAI_AUTH_WEBHOOK_SECRET       HMAC secret of the webhook stub (default webhook-secret)
#   BAI_AUTH_STATE_DIR            certificate and binary directory
#                                 (default ${XDG_CACHE_HOME:-$HOME/.cache}/bai-auth-local)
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
WAIT_SECONDS="${BAI_AUTH_WAIT_SECONDS:-240}"
LDAP_BIND_DN="cn=admin,dc=example,dc=org"
KEYCLOAK="http://127.0.0.1:${BAI_AUTH_KEYCLOAK_PORT}"
WEBHOOK="http://127.0.0.1:${BAI_AUTH_WEBHOOK_PORT}"

compose() {
  docker compose -f "$COMPOSE_FILE" "$@"
}

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "auth-local: $1 is required" >&2; exit 1; }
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
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go -C "$ROOT" build -o "$BAI_AUTH_STATE_DIR/bin/webhookstub" ./tools/webhookstub
}

make_certs() {
  local dir="$BAI_AUTH_STATE_DIR/certs"
  mkdir -p "$dir"
  if [ ! -f "$dir/ldap.crt" ]; then
    openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=localhost" \
      -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" \
      -keyout "$dir/ldap.key" -out "$dir/ldap.crt" 2>/dev/null
  fi
  cp "$ROOT/deploy/auth/local/ldap/dhparam.pem" "$dir/dhparam.pem"
  chmod 644 "$dir"/ldap.key "$dir"/ldap.crt "$dir"/dhparam.pem
}

wait_for() {
  local name="$1"
  shift
  local deadline=$((SECONDS + WAIT_SECONDS))
  until "$@" >/dev/null 2>&1; do
    if [ "$SECONDS" -ge "$deadline" ]; then
      echo "auth-local: $name did not become ready in ${WAIT_SECONDS}s (docker compose -f $COMPOSE_FILE logs)" >&2
      exit 1
    fi
    sleep 2
  done
  echo "ready: $name"
}

ldap_starttls_bind() {
  local out
  out="$(compose exec -T -e LDAPTLS_CACERT=/container/service/slapd/assets/certs/ldap.crt ldap \
    ldapsearch -x -ZZ -H ldap://localhost -D "$LDAP_BIND_DN" -w "$BAI_AUTH_LDAP_ADMIN_PASSWORD" \
    -b "uid=lara,ou=people,dc=example,dc=org" -s base entryUUID </dev/null)"
  grep -q '^entryUUID:' <<<"$out"
}

webhook_ok() {
  local body sig
  body='{"apiVersion":"v1","username":"ok-user","password":"stub-pass"}'
  sig="sha256=$(printf '%s' "$body" | openssl dgst -sha256 -hmac "$BAI_AUTH_WEBHOOK_SECRET" | awk '{print $NF}')"
  curl -fsS -H "X-Signature: $sig" -d "$body" "$WEBHOOK/authenticate"
}

cmd_up() {
  need docker; need go; need openssl; need curl
  make_certs
  build_stub
  compose up -d
  wait_for "keycloak realm bai-a" curl -fsS "$KEYCLOAK/realms/bai-a/.well-known/openid-configuration"
  wait_for "keycloak realm bai-b" curl -fsS "$KEYCLOAK/realms/bai-b/.well-known/openid-configuration"
  wait_for "ldap starttls" ldap_starttls_bind
  wait_for "webhook" webhook_ok
}

cmd_down() {
  need docker
  BAI_AUTH_STATE_DIR="${BAI_AUTH_STATE_DIR}" compose down -v --remove-orphans
  rm -rf "${BAI_AUTH_STATE_DIR:?}/bin" "${BAI_AUTH_STATE_DIR:?}/certs"
  rmdir "$BAI_AUTH_STATE_DIR" 2>/dev/null || true
}

cmd_env() {
  cat <<ENV
# Keycloak realm bai-a: OIDC instance (slug a)
BAI_AUTH_OIDC_A_ISSUER=$KEYCLOAK/realms/bai-a
BAI_AUTH_OIDC_A_CLIENT_ID=bai-a
BAI_AUTH_OIDC_A_CLIENT_SECRET=a-client-secret
# Keycloak realm bai-b: OIDC instance (slug b)
BAI_AUTH_OIDC_B_ISSUER=$KEYCLOAK/realms/bai-b
BAI_AUTH_OIDC_B_CLIENT_ID=bai-b
BAI_AUTH_OIDC_B_CLIENT_SECRET=b-client-secret
# OAuth2 instance on realm bai-a
BAI_AUTH_OAUTH2_CLIENT_ID=bai-a-oauth2
BAI_AUTH_OAUTH2_CLIENT_SECRET=a-oauth2-secret
BAI_AUTH_OAUTH2_AUTHORIZATION_URL=$KEYCLOAK/realms/bai-a/protocol/openid-connect/auth
BAI_AUTH_OAUTH2_TOKEN_URL=$KEYCLOAK/realms/bai-a/protocol/openid-connect/token
BAI_AUTH_OAUTH2_USERINFO_URL=$KEYCLOAK/realms/bai-a/protocol/openid-connect/userinfo
# LDAP (StartTLS on the same port)
BAI_AUTH_LDAP_URL=ldap://127.0.0.1:${BAI_AUTH_LDAP_PORT}
BAI_AUTH_LDAP_BIND_DN=$LDAP_BIND_DN
BAI_AUTH_LDAP_BIND_PASSWORD=$BAI_AUTH_LDAP_ADMIN_PASSWORD
BAI_AUTH_LDAP_BASE_DN=ou=people,dc=example,dc=org
BAI_AUTH_LDAP_USER_FILTER=(uid=%s)
BAI_AUTH_LDAP_SUBJECT_ATTRIBUTE=entryUUID
BAI_AUTH_LDAP_CA_FILE=$BAI_AUTH_STATE_DIR/certs/ldap.crt
# Webhook stub
BAI_AUTH_WEBHOOK_URL=$WEBHOOK/authenticate
BAI_AUTH_WEBHOOK_SECRET=$BAI_AUTH_WEBHOOK_SECRET
ENV
}

case "${1:-}" in
  up) cmd_up ;;
  down) cmd_down ;;
  env) cmd_env ;;
  *) echo "usage: auth-local.sh up|down|env" >&2; exit 2 ;;
esac
