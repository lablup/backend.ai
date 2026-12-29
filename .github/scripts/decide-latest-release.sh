#!/usr/bin/env bash
#
# Decide whether a final release takes the repository's "Latest" mark.
#
#   decide-latest-release.sh <repo> <version>
#
#     <repo>     the repository to ask, e.g. lablup/backend.ai
#     <version>  the final release about to be published, e.g. 26.10.2
#
# Prints `true` when no published final release has a higher version than
# <version>; `false` otherwise, with that release on stderr. GitHub's own choice
# also weighs the date, so a later patch of an older series would take the mark.
#
# The arguments decide everything -- no CI environment is read and nothing has
# to be checked out. `gh` takes its credentials from GH_TOKEN under CI and from
# `gh auth login` elsewhere. Run it against the live repository:
#
#   .github/scripts/decide-latest-release.sh lablup/backend.ai 26.10.2
set -e

usage() {
  echo "Usage: $0 <repo> <version>"
  echo "  <repo>     the repository to ask, e.g. lablup/backend.ai"
  echo "  <version>  the final release about to be published, e.g. 26.10.2"
}

case "${1:-}" in
  -h|--help) usage; exit 0 ;;
esac
if [ "$#" -ne 2 ]; then
  echo "Error: expected <repo> <version>" >&2
  usage >&2
  exit 2
fi
repo="$1"
version="$2"

released=$(gh release list --repo "$repo" --limit 1000 \
  --exclude-drafts --exclude-pre-releases --json tagName --jq '.[].tagName')
highest=$(printf '%s\n' "$released" "$version" | sort -V | tail -n 1)
if [ "$highest" != "$version" ]; then
  echo "$highest is higher than $version." >&2
  echo false
  exit 0
fi
echo true
