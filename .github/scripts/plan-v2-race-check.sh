#!/usr/bin/env bash
#
# Decide whether the scheduled race check has to run on a commit.
#
#   plan-v2-race-check.sh <repository> <workflow-file> <commit> [--always]
#
#     <repository>      owner/name
#     <workflow-file>   the workflow whose earlier runs on main are read
#     <commit>          the commit to check
#     --always          run without reading the earlier runs
#
# Prints `run=true` or `run=false`, then `commit=<commit>` and `last-checked=<sha>` (empty when no
# checked commit is found). It changes nothing.
#
# A commit is checked when the step `Test` of a job named `race v2@<sha>` ended in success or in
# failure. A cancelled or timed out step, a step that did not start and a skipped job do not count.
# The newest 100 runs are read; with no checked commit in them the answer is `run=true`.
#
# Needs `gh` (with a token that reads Actions) and `jq`.
set -euo pipefail

usage() {
  echo "Usage: $0 <repository> <workflow-file> <commit> [--always]"
}

always=0
positional=()
while [ "$#" -gt 0 ]; do
  case "$1" in
    --always) always=1 ;;
    -h|--help) usage; exit 0 ;;
    -*) echo "Error: unknown option: $1" >&2; usage >&2; exit 2 ;;
    *) positional+=("$1") ;;
  esac
  shift
done
if [ "${#positional[@]}" -ne 3 ]; then
  echo "Error: expected <repository> <workflow-file> <commit>" >&2
  usage >&2
  exit 2
fi
repository="${positional[0]}"
workflow="${positional[1]}"
commit="${positional[2]}"

last=""
if [ "$always" = 0 ]; then
  response=$(gh api "repos/$repository/actions/workflows/$workflow/runs?branch=main&per_page=100")
  runs=$(jq -r '.workflow_runs[].id' <<< "$response")
  # Newest first.
  for run in $runs; do
    jobs=$(gh api "repos/$repository/actions/runs/$run/jobs?filter=all&per_page=100")
    last=$(jq -r '
      [ .jobs[]
        | select(.name | startswith("race v2@"))
        | select(any(.steps[]?;
            .name == "Test" and (.conclusion == "success" or .conclusion == "failure"))) ]
      | sort_by(.started_at) | last | .name // "" | ltrimstr("race v2@")' <<< "$jobs")
    if [ -n "$last" ]; then
      break
    fi
  done
fi

if [ "$last" = "$commit" ]; then
  echo "run=false"
else
  echo "run=true"
fi
echo "commit=$commit"
echo "last-checked=$last"
