#!/usr/bin/env bash
#
# Choose the commit of `v2` for the full check and decide whether it has to be checked.
#
#   plan-v2-full-check.sh <repository> <workflow-file> [--commit <sha>] [--always]
#
#     <repository>      owner/name
#     <workflow-file>   the workflow whose earlier runs on main are read
#     --commit <sha>    40 hexadecimal digits of a commit on v2; empty or absent takes the newest
#     --always          check without reading the earlier runs
#
# Prints `run=true` or `run=false`, then `commit=<sha>` and `checked-by=<run id>` (empty unless
# `run=false`). It fails on a commit that is not the tip of `v2` or an ancestor of it. It changes
# nothing.
#
# A commit is checked when one run has, for each of the jobs `lint v2@<sha>`, `test v2@<sha>` and
# `race v2@<sha>`, its step (`Lint`, `Test`, `Test`) ended in success or in failure. A cancelled or
# timed out step, a step that did not start and a skipped job do not count. Of the newest 100 runs,
# those last updated before the commit was made are not read.
#
# Needs `gh` (with a token that reads Actions) and `jq`.
set -euo pipefail

usage() {
  echo "Usage: $0 <repository> <workflow-file> [--commit <sha>] [--always]"
}

always=0
input=""
positional=()
while [ "$#" -gt 0 ]; do
  case "$1" in
    --always) always=1 ;;
    # The next argument is the value whatever it looks like.
    --commit) input="${2?--commit needs a value}"; shift ;;
    -h|--help) usage; exit 0 ;;
    -*) echo "Error: unknown option: $1" >&2; usage >&2; exit 2 ;;
    *) positional+=("$1") ;;
  esac
  shift
done
if [ "${#positional[@]}" -ne 2 ]; then
  echo "Error: expected <repository> <workflow-file>" >&2
  usage >&2
  exit 2
fi
repository="${positional[0]}"
workflow="${positional[1]}"

if [ -z "$input" ]; then
  response=$(gh api "repos/$repository/commits/v2")
  commit=$(jq -r '.sha' <<< "$response")
  made=$(jq -r '.commit.committer.date' <<< "$response")
else
  if [[ ! "$input" =~ ^[0-9a-fA-F]{40}$ ]]; then
    echo "Error: the commit must be 40 hexadecimal digits" >&2
    exit 1
  fi
  commit=$(tr 'A-F' 'a-f' <<< "$input")
  # `v2` compared with the commit as the base: `ahead` or `identical` only when the commit is in
  # the history of `v2`. A commit of a fork or of a pull request is `diverged` or `behind`.
  if ! response=$(gh api "repos/$repository/compare/$commit...v2?per_page=1"); then
    echo "Error: cannot compare $commit with v2; the repository may not have it" >&2
    exit 1
  fi
  status=$(jq -r '.status' <<< "$response")
  if [ "$status" != ahead ] && [ "$status" != identical ]; then
    echo "Error: $commit is not on v2 (compare status: $status)" >&2
    exit 1
  fi
  made=$(jq -r '.base_commit.commit.committer.date' <<< "$response")
fi

checked_by=""
if [ "$always" = 0 ]; then
  response=$(gh api "repos/$repository/actions/workflows/$workflow/runs?branch=main&per_page=100")
  # `updated_at`, not the start: a run that waited for another one takes a commit made after it
  # was created.
  runs=$(jq -r --arg made "$made" '.workflow_runs[] | select(.updated_at >= $made) | .id' <<< "$response")
  for run in $runs; do
    jobs=$(gh api "repos/$repository/actions/runs/$run/jobs?filter=all&per_page=100")
    checked=$(jq -r --arg commit "$commit" '
      .jobs as $jobs
      | def ended($job; $step):
          any($jobs[];
            .name == "\($job) v2@\($commit)"
            and any(.steps[]?;
              .name == $step and (.conclusion == "success" or .conclusion == "failure")));
        ended("lint"; "Lint") and ended("test"; "Test") and ended("race"; "Test")' <<< "$jobs")
    if [ "$checked" = true ]; then
      checked_by="$run"
      break
    fi
  done
fi

if [ -n "$checked_by" ]; then
  echo "run=false"
else
  echo "run=true"
fi
echo "commit=$commit"
echo "checked-by=$checked_by"
