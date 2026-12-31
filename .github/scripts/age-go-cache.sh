#!/usr/bin/env bash
#
# Set the modification time of every file in a Go build cache two hours back.
# golangci-lint's cache is a copy of the Go build cache code and takes the same command.
#
#   age-go-cache.sh <cache-dir> <marker-file> [--dry-run]
#
#     <cache-dir>    the GOCACHE directory
#     <marker-file>  created with the same time; `go run ./tools/gocache prune` compares with it
#     --dry-run      report the time; change nothing
#
# Go refreshes the modification time of an entry it uses when it is more than one hour old
# (cmd/go/internal/cache), and removes entries older than five days. Two hours back is
# inside both limits: after the run, an action entry (`-a`) still at the marker's time was not used.

set -euo pipefail

dir=${1:?usage: age-go-cache.sh <cache-dir> <marker-file> [--dry-run]}
marker=${2:?usage: age-go-cache.sh <cache-dir> <marker-file> [--dry-run]}
dry_run=${3:-}
if [ -n "$dry_run" ] && [ "$dry_run" != "--dry-run" ]; then
  echo "usage: age-go-cache.sh <cache-dir> <marker-file> [--dry-run]" >&2
  exit 2
fi

# GNU date, then BSD date.
stamp=$(date -u -d '2 hours ago' +%Y%m%d%H%M.%S 2>/dev/null || date -u -v-2H +%Y%m%d%H%M.%S)

if [ "$dry_run" = "--dry-run" ]; then
  echo "would set $dir and $marker to $stamp UTC"
  exit 0
fi

TZ=UTC touch -t "$stamp" "$marker"
if [ -d "$dir" ]; then
  find "$dir" -mindepth 1 -exec env TZ=UTC touch -t "$stamp" {} +
fi
