#!/usr/bin/env bash
#
# Delete the files of a Go build cache that the run did not use.
#
#   prune-go-cache.sh <cache-dir> <marker-file> [--dry-run]
#
#     <cache-dir>    the GOCACHE directory
#     <marker-file>  the file age-go-cache.sh created; a file not newer than it is removed
#     --dry-run      list the files; delete nothing
#
# An entry the run used or created is newer than the marker (see age-go-cache.sh).

set -euo pipefail

dir=${1:?usage: prune-go-cache.sh <cache-dir> <marker-file> [--dry-run]}
marker=${2:?usage: prune-go-cache.sh <cache-dir> <marker-file> [--dry-run]}
dry_run=${3:-}

[ -d "$dir" ] || exit 0

if [ "$dry_run" = "--dry-run" ]; then
  find "$dir" -type f ! -newer "$marker" -print
  exit 0
fi

find "$dir" -type f ! -newer "$marker" -delete
find "$dir" -mindepth 1 -type d -empty -delete
