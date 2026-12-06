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

if [ ${#PY_FILES[@]} -eq 0 ]; then
  echo "No staged Python or BUILD files; skipping ruff and ty."
  exit 0
fi

if ! command -v uv >/dev/null 2>&1; then
  echo "❌ uv is not installed. Install it (https://docs.astral.sh/uv/) to run the pre-commit ruff and ty checks." >&2
  exit 1
fi

# ruff and flake8 from the `lint` group of pyproject.toml, in a gitignored venv
install_lint_venv() {
  uv venv --quiet --allow-existing dist/devtools-venv
  uv pip install --quiet --python dist/devtools-venv --group pyproject.toml:lint
}
install_lint_venv
RUFF=(dist/devtools-venv/bin/ruff)
FLAKE8=(dist/devtools-venv/bin/flake8)

EXIT_CODE=0

echo "Running pre-commit checks ($("${RUFF[@]}" --version))..."

# 1. Auto-format
echo "✓ Formatting..."
if ! "${RUFF[@]}" format --check --force-exclude "${PY_FILES[@]}"; then
  "${RUFF[@]}" format --force-exclude "${PY_FILES[@]}" || true
  echo "❌ Files were reformatted. Review the changes, stage them with git add and commit again."
  EXIT_CODE=1
fi

# 2. Linting
echo "✓ Linting..."
if ! "${RUFF[@]}" check --force-exclude "${PY_FILES[@]}"; then
  echo "❌ Linting failed"
  EXIT_CODE=1
fi

# 3. Repository rules (tools/flake8-plugins)
echo "✓ Checking repository rules..."
if ! "${FLAKE8[@]}" "${PY_FILES[@]}"; then
  echo "❌ Repository rules failed"
  EXIT_CODE=1
fi

# 4. Type check (./ty installs the ty of the `typecheck` group into dist/devtools-venv)
TY_FILES=()
for f in "${PY_FILES[@]}"; do
  case "$f" in
    *.py|*.pyi) TY_FILES+=("$f") ;;
  esac
done
if [ ${#TY_FILES[@]} -gt 0 ]; then
  TY_VENV=$(python3 -I -c 'import re,sys;print(re.search(r"(?m)^python = \"([^\"]+)\"", open(sys.argv[1]).read()).group(1))' pyproject.toml)
  if [ ! -d "$TY_VENV" ]; then
    echo "⚠️  Skipping the type check: $TY_VENV does not exist. Run 'pants export --resolve=python-default'."
  else
    echo "✓ Type checking..."
    if ! ./ty check --force-exclude --no-progress --output-format concise "${TY_FILES[@]}"; then
      echo "❌ Type check failed"
      EXIT_CODE=1
    fi
  fi
fi

if [ $EXIT_CODE -ne 0 ]; then
  echo ""
  echo "❌ Pre-commit checks failed. Please fix the issues above."
  exit $EXIT_CODE
fi

echo ""
echo "✅ All pre-commit checks passed"
exit 0
