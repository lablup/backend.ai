#! /bin/bash

# Make it interruptible.
PGID="$(ps -o pgid= $$ | tr -d ' ')"
cleanup() {
  local sig="$1"
  trap - SIGINT SIGTERM
  echo -e "Pre-push hook is interrupted ($sig)." >&2
  kill -s "${sig}" -- "-${PGID}"
}
trap 'cleanup INT' SIGINT
trap 'cleanup TERM' SIGTERM

# --- Hook Body ---
set -Eeuo pipefail

cd "$(git rev-parse --show-toplevel)"

BASE="origin/v2"
ZERO="0000000000000000000000000000000000000000"
HEAD_SHA="$(git rev-parse HEAD)"

# git passes one line per pushed ref: <local ref> <local sha> <remote ref> <remote sha>.
CHECK=0
while read -r local_ref local_sha _remote_ref _remote_sha; do
  case "$local_ref" in
    refs/heads/*) ;;
    *) continue ;;
  esac
  [ "$local_sha" = "$ZERO" ] && continue
  if [ "$local_sha" != "$HEAD_SHA" ]; then
    echo "Pushing $local_ref, which is not checked out; skipping the document check." >&2
    continue
  fi
  CHECK=1
done

if [ "$CHECK" -eq 0 ]; then
  exit 0
fi

# The checks read the working tree, not the commit. The paths they read: the documents and
# `doclint.yaml` and `glossary/registry/` (doclint), `api/` (apischema).
CHECKED_PATHS=('*.md' 'doclint.yaml' 'glossary/registry' 'api')

# A tracked file with an uncommitted change fails anywhere; an untracked file fails in the paths above.
if [ -n "$(git status --porcelain --untracked-files=no)" ] ||
  [ -n "$(git ls-files --others --exclude-standard -- "${CHECKED_PATHS[@]}")" ]; then
  echo "❌ The working tree has uncommitted changes: commit or stash the changes before you push" >&2
  exit 1
fi

EXIT=0

echo "✓ Checking documents changed since $BASE..."
if ! go run ./tools/doclint check --base "$BASE" --allow-one-side="${ALLOW_ONE_SIDE:-false}"; then
  echo "❌ Document check failed: write the English and the Korean document of each pair and commit both before you push"
  EXIT=1
fi

echo "✓ Checking the merged API schemas..."
if ! go run ./tools/apischema check; then
  echo "❌ API schema check failed"
  EXIT=1
fi

exit "$EXIT"
