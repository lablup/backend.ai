#!/usr/bin/env bash
#
# Report the `tests/component/` tests a pull request adds for a manager component
# that has scenario tests (`tests/scenario/bai_scenario/manager/<component>/`).
# Those components are verified by their scenario tests (`tests/AGENTS.md`).
#
#   check-component-test-location.sh --base-sha <sha> --head-sha <sha>
#
#     --base-sha <sha>  the commit the pull request would be merged into
#     --head-sha <sha>  the commit it would be merged from
#
# One finding per line on stdout, exit 1 when there is one:
#   - a new `tests/component/<component>/**/test_*.py` file: `<path>`
#   - a `def test_` / `async def test_` line added to an existing one: `<path>:<line>`
# `<component>` is the first directory under `tests/component/`; only the same name
# matches (`session_v2` is not `session`). Other files and edits pass.
#
# Reproduce a decision against your own checkout:
#
#   .github/scripts/check-component-test-location.sh \
#     --base-sha origin/main --head-sha HEAD

set -euo pipefail

usage() {
  echo "Usage: $0 --base-sha <sha> --head-sha <sha>"
  echo "  --base-sha <sha>  the commit the pull request would be merged into"
  echo "  --head-sha <sha>  the commit it would be merged from"
}

base_sha=""
head_sha=""

while [ "$#" -gt 0 ]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    *) [ "$#" -ge 2 ] || { echo "Error: $1 requires a value" >&2; usage >&2; exit 2; } ;;
  esac
  case "$1" in
    --base-sha) base_sha="$2"; shift ;;
    --head-sha) head_sha="$2"; shift ;;
    *) echo "Error: unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

if [ -z "$base_sha" ] || [ -z "$head_sha" ]; then
  echo "Error: --base-sha and --head-sha are required" >&2
  usage >&2
  exit 2
fi

scenario_root="tests/scenario/bai_scenario/manager"
pathspec='tests/component/*/test_*.py'

has_scenario() {
  [ -n "$(git ls-tree -d --name-only "$head_sha" "$scenario_root/$1" 2>/dev/null)" ]
}

component_of() {
  local rest="${1#tests/component/}"
  printf '%s\n' "${rest%%/*}"
}

added=$(git diff --name-only --diff-filter=A "$base_sha...$head_sha" -- "$pathspec") || {
  echo "Error: git diff failed for $base_sha...$head_sha" >&2
  exit 2
}
patch=$(git diff -U0 --diff-filter=M "$base_sha...$head_sha" -- "$pathspec") || {
  echo "Error: git diff failed for $base_sha...$head_sha" >&2
  exit 2
}

findings=""
while IFS= read -r path; do
  [ -n "$path" ] || continue
  case "$path" in tests/component/*/*) ;; *) continue ;; esac
  if has_scenario "$(component_of "$path")"; then
    findings+="$path"$'\n'
  fi
done <<< "$added"

modified=$(printf '%s\n' "$patch" | awk '
  /^\+\+\+ b\// { file = substr($0, 7); next }
  /^@@ / {
    match($0, /\+[0-9]+/)
    line = substr($0, RSTART + 1, RLENGTH - 1) + 0
    next
  }
  /^\+/ {
    if ($0 ~ /^\+[ \t]*(async[ \t]+)?def test_/) print file ":" line
    line++
  }
')
while IFS= read -r finding; do
  [ -n "$finding" ] || continue
  path="${finding%:*}"
  case "$path" in tests/component/*/*) ;; *) continue ;; esac
  if has_scenario "$(component_of "$path")"; then
    findings+="$finding"$'\n'
  fi
done <<< "$modified"

if [ -z "$findings" ]; then
  echo "The pull request adds no component test for a component with scenario tests." >&2
  exit 0
fi

printf '%s' "$findings"
echo "A manager component with tests/scenario/bai_scenario/manager/<component>/ takes no new tests in tests/component/: add the scenario to the scenario tests. See tests/AGENTS.md." >&2
exit 1
