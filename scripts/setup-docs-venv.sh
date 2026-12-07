#! /bin/bash
# Build dist/docs-venv for building the docs: the Python version in pants.toml with docs/requirements.txt.
# Activate it with `source dist/docs-venv/bin/activate` before running `make` in docs/.
ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
PYVER=$(sed -n 's/^interpreter_constraints = \["CPython==\([0-9.]*\)"\]$/\1/p' "$ROOT/pants.toml")
if [ -z "$PYVER" ]; then
  >&2 echo "Could not read the Python version from the interpreter_constraints of pants.toml"
  exit 1
fi
uv venv -q --allow-existing --python "$PYVER" "$ROOT/dist/docs-venv" \
  && uv pip install -q --python "$ROOT/dist/docs-venv" -r "$ROOT/docs/requirements.txt" \
  || exit 1
echo "Built dist/docs-venv (Python $PYVER). Run: source dist/docs-venv/bin/activate"
