#! /bin/bash

# Make it interruptible.
PGID="$(ps -o pgid= $$ | tr -d ' ')"
cleanup() {
  local sig="$1"
  trap - SIGINT SIGTERM
  echo -e "Pre-commit hook is interrupted ($sig)." >&2
  kill -s "${sig}" -- "-${PGID}"
}
trap 'cleanup INT' SIGINT
trap 'cleanup TERM' SIGTERM

# --- Hook Body ---
set -Eeuo pipefail

cd "$(git rev-parse --show-toplevel)"

PY_FILES=()
while IFS= read -r -d '' f; do
  PY_FILES+=("$f")
done < <(git diff --cached --name-only --diff-filter=ACMR -z -- '*.py' '*.pyi' 'BUILD' '*/BUILD')

MD_FILES=()
while IFS= read -r -d '' f; do
  MD_FILES+=("$f")
done < <(git diff --cached --name-only --diff-filter=ACMR -z -- '*.md')

EXIT_CODE=0

if [ ${#PY_FILES[@]} -gt 0 ]; then
  if ! command -v uv >/dev/null 2>&1; then
    echo "❌ uv is not installed. Install it (https://docs.astral.sh/uv/) to run the pre-commit format check." >&2
    exit 1
  fi

  # ./ruff installs the ruff of the `lint` group of pyproject.toml into dist/devtools-venv
  RUFF_VERSION=$(./ruff --version)
  echo "✓ Checking the format (${RUFF_VERSION})..."
  if ! ./ruff format --check --force-exclude "${PY_FILES[@]}"; then
    ./ruff format --force-exclude "${PY_FILES[@]}" || true
    echo "❌ Files were reformatted. Review the changes, stage them with git add and commit again."
    EXIT_CODE=1
  fi
fi

# A merge commit stages the documents of the merged branch, so their words are not checked.
if [ ${#MD_FILES[@]} -gt 0 ] && ! git rev-parse -q --verify MERGE_HEAD >/dev/null; then
  echo "✓ Checking words..."
  if ! python3 scripts/knowledge/check_words.py --staged; then
    echo "❌ Rejected words in the staged documents (see GLOSSARY.md)."
    EXIT_CODE=1
  fi
fi

if [ $EXIT_CODE -ne 0 ]; then
  echo ""
  echo "❌ Pre-commit checks failed. Please fix the issues above."
  exit $EXIT_CODE
fi

echo "✅ All pre-commit checks passed"
exit 0
