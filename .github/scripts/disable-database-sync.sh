#!/usr/bin/env bash
#
# Turn off the disk synchronization of a throwaway PostgreSQL server.
#
#   disable-database-sync.sh <database-url> [--dry-run]
#
#     <database-url>   the server to change, connected to as a superuser
#     --dry-run        print the statements; run nothing
#
# A test database is dropped with its container, so it needs no crash safety.
# It sets fsync and full_page_writes to off for the whole server, reloads the
# configuration and fails unless `SHOW` prints off for both. Both apply on
# reload, so the server is not restarted. Never run it against a database whose
# data matters.
#
# synchronous_commit stays on: with it off a commit returns before its WAL is
# written, and `pg_current_wal_lsn()`, the write position that replica reads
# compare with, may not have moved yet.
#
# Needs `psql`. The arguments decide everything -- no CI environment is read.
set -euo pipefail

usage() {
  echo "Usage: $0 <database-url> [--dry-run]"
}

dry_run=0
positional=()
while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run) dry_run=1 ;;
    -h|--help) usage; exit 0 ;;
    -*) echo "Error: unknown option: $1" >&2; usage >&2; exit 2 ;;
    *) positional+=("$1") ;;
  esac
  shift
done
if [ "${#positional[@]}" -ne 1 ]; then
  echo "Error: expected <database-url>" >&2
  usage >&2
  exit 2
fi
url="${positional[0]}"

settings=(fsync full_page_writes)

# ALTER SYSTEM cannot run inside a transaction block, so each statement is its
# own `-c`.
statements=()
for setting in "${settings[@]}"; do
  statements+=(-c "ALTER SYSTEM SET $setting = off")
done
statements+=(-c "SELECT pg_reload_conf()")

if [ "$dry_run" = 1 ]; then
  printf '%s\n' "${statements[@]}" | grep -v '^-c$'
  exit 0
fi

psql "$url" -X -q -v ON_ERROR_STOP=1 "${statements[@]}" > /dev/null

# A new session, which starts after the reload.
for setting in "${settings[@]}"; do
  value=$(psql "$url" -X -A -t -v ON_ERROR_STOP=1 -c "SHOW $setting")
  echo "SHOW $setting: $value"
  if [ "$value" != off ]; then
    echo "Error: $setting is $value, expected off" >&2
    exit 1
  fi
done
