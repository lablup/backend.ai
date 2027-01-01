# Build System and Development Commands

This project uses **Pants** (version 2) for packaging, lockfiles, the exported virtualenvs, BUILD file
checks and tests. ruff, flake8 and import-linter run outside Pants. ty runs outside Pants with `./ty`,
or through Pants with `pants check`, which is slower.

## BUILD Files Policy

**Critical rules:**

### Source Code (`src/` directory)
- **Do not add BUILD files for new Python modules or packages**
- Pants automatically detects Python files without explicit BUILD declarations
- Only top-level component BUILD files exist (for example, `src/ai/backend/manager/BUILD`)
- Maintainers own these files and rarely update them

### Test Code (`tests/` directory)
- **Must add BUILD files for new test directories**
- Use `python_tests()` for test modules
- Use `python_testutils()` for shared test utilities
- Do not list dependencies explicitly; Pants infers them from imports

**When to Update BUILD Files:**
- Creating new test directories → Add `BUILD` with `python_tests()`
- Adding test utilities → Add `BUILD` with `python_testutils()`
- Do not add them for source code changes

## Quality Enforcement

**Fix all quality issues immediately, without exception.**

* **Do not suppress linter and type checker errors**
  - Do not use `# noqa` comments to suppress linter warnings
  - Do not use `# type: ignore` comments to suppress type checker errors
  - Fix the root cause instead:
    - Restructure code to avoid the issue
    - Add proper type annotations
    - Refactor to eliminate circular dependencies
  - Use suppression comments only as a last resort with clear justification

* **Fix all quality issues discovered during development**
  - Fix lint, type check, or test errors as soon as you find them
  - This applies even when the errors are unrelated to your current work
  - Do not skip quality issues because they are not part of your change
  - Maintaining codebase quality is a shared responsibility

## Automated Quality Checks

### Git Pre-commit Hook (`scripts/pre-commit.sh`)
- Runs on every `git commit`
- Checks the format of staged Python and BUILD files with `./ruff format`; a file that it rewrites blocks the commit, so stage it and commit again
- Runs `scripts/knowledge/check_words.py --staged` when `.md` files are staged, except in a merge commit
- Does not lint or type check; see Checks before a Pull Request
- Bypass with `git commit --no-verify` for work-in-progress commits, but not on main or release branches

### Git Pre-push Hook (`scripts/pre-push.sh`)
- Runs no check; the file stays because installed hooks call it

### Checks before a Pull Request
Commit your changes, then run the default checks of `.devflow.yaml` with [devflow](https://github.com/lablup/devflow):

```bash
go install github.com/lablup/devflow/cmd/devflow@main
devflow verify
```

- Runs `./ruff check`, `./flake8` and `./ty check` on the files changed from `origin/main`
- `ty` needs the virtualenv that `pants export --resolve=python-default` creates
- When a pull request changes code, CI lints and type checks the whole tree but usually runs only the tests of the changed targets and their dependents; a release pull request and one into a version branch run every test
- Visibility rules run only in CI (`pants lint`)

### Ruff
- Runs outside Pants. `pyproject.toml` holds the version (`[dependency-groups] lint`), the rules and the paths (`[tool.ruff]`)
- CI, `./ruff` and `scripts/release.sh` install it with `uv pip install --group pyproject.toml:lint`; `./ruff` and `release.sh` into `dist/devtools-venv`
- CI checks every file on every run; `pants lint` runs only the visibility rules
- BUILD files are formatted by ruff and not linted; `pants update-build-files` does not format them

### Flake8
- Runs the repository rules that ruff cannot express (`tools/flake8-plugins/README.md`), outside Pants
- The `lint` group installs flake8 and the plugin; `[tool.flake8]` in `pyproject.toml` holds the rules that are on and the paths
- `./flake8` installs the `lint` group into `dist/devtools-venv` when needed and runs flake8
- CI checks every file on every run

### Import Linter
- Checks the layer import contracts of `[tool.importlinter]` in `pyproject.toml`, outside Pants
- The `lint` group installs import-linter; `./lint-imports` runs it with `PYTHONPATH=src` and `--config pyproject.toml`
- CI checks every contract on every run; the pre-commit hook does not run it

## Running Pants Commands

**Basic Structure:**
```bash
pants {global-options} {subcommand} {subcommand-options} {targets}
pants {subcommand} {targets} -- {arguments-passed-to-spawned-processes}
```

**Global Options:**
- `--no-colors`: Remove color codes (useful for piped output)
- `--no-dynamic-ui`: Remove progress bars (useful for piped output)

**Target Patterns:**
- All files: `::`
- Directory subtree: `path/to/subpkg::`
- Changed files: `--changed-since=HEAD~1`
- Changed and dependents: `--changed-dependents=transitive --changed-since=HEAD~1`

## Common Commands

### Code Quality
```bash
# Install the pinned ruff and flake8
uv venv --allow-existing dist/devtools-venv
uv pip install --python dist/devtools-venv --group pyproject.toml:lint

# Format code (Python and BUILD files)
./ruff format

# Lint code and fix auto-fixable issues
./ruff check --fix

# Check the repository rules
./flake8

# Check the import contracts (./lint-imports installs the `lint` group into dist/devtools-venv)
./lint-imports

# Check the visibility rules
pants lint --changed-since=HEAD~1

# Type check (./ty installs the ty of the `typecheck` group of pyproject.toml into dist/devtools-venv)
./ty check
# The same check through Pants (the `ty_check` plugin of tools/pants-plugins), slower
pants check ::

# Run tests
pants test tests/unit/manager::
```

### Dependency Management

**Lock Files:**
- `python.lock` - Main source tree dependencies (python-default)
- `tools/*.lock` - Tool-specific dependencies (coverage-py, towncrier, setuptools, pants plugins)

**Commands:**
```bash
# Export Python virtualenv for development
pants export --resolve=python-default

# Update lock files after requirements.txt changes
pants generate-lockfiles --resolve=python-default

# Re-export virtualenv after lock file update
pants export --resolve=python-default
```

### Changing the Python version

Pants finds the Python through `[python-bootstrap].search_path` in `.pants.rc`, which
`scripts/install-dev.sh` sets to the `bin` directory of the uv-managed Python. The directory name
holds the patch version, so every version change makes the setting stale.

The change that bumps the version updates and commits:

| File | Value |
|---|---|
| `pants.toml` | `[python].interpreter_constraints` |
| `pyproject.toml` | `requires-python`, `[tool.ty.environment].python`, `[tool.pyright].venv` |
| `scripts/python.sh`, `scripts/pyscript.sh` | `PYVER` |
| `tools/build-macros.py` | `--scie-python-version` |
| `README.md`, `src/ai/backend/README.md`, `docs/install/install-from-package/os-preparation.rst` | The required CPython version |
| `*.lock` | `pants generate-lockfiles` |

Every checkout, including the one making the change, then runs the following, also after pulling a
version change. `scripts/install-dev.sh` does the first three commands.

```bash
PYVER=$(sed -n 's/^interpreter_constraints = \["CPython==\([0-9.]*\)"\]$/\1/p' pants.toml)
uv python install "$PYVER"
scripts/pyscript.sh scripts/tomltool.py -f .pants.rc set 'python-bootstrap.search_path' \
  "['$(dirname "$(uv python find --managed-python "$PYVER")")']"
rm -rf dist/export
pants export --resolve=python-default --resolve=python-kernel --resolve=towncrier
scripts/setup-docs-venv.sh   # only when dist/docs-venv exists
```

Then point the editor interpreter at `dist/export/python/virtualenvs/python-default/<version>/bin/python`.
A Pants error that no interpreter matches `CPython==<version>` means `.pants.rc` was not updated.

### Running Project Entrypoints

**Using skills** (recommended):
- `/local-dev` - Start, stop and restart the component servers
- `/bai-cli` - Run the `./bai` (v2) CLI

**Manual execution:**
```bash
# Run component CLI
./backend.ai {component} {subcommand}

# Execute Python module in project virtualenv
./py -m {module}

# Run the pinned ty and ruff
./ty check
./ruff check
```

See `.claude/skills/local-dev/SKILL.md` and `.claude/skills/bai-cli/SKILL.md` for detailed operations.

## Database Schema Management

This project uses Alembic for three separate databases.

**Using skills** (recommended):
- `/db-migrate` - Check the schema version and apply pending migrations

**Manual execution:**
```bash
./py -m alembic -c {alembic-ini-path} {command}
```

**Available Configs:**
- `alembic.ini` - Manager database
- `alembic-accountmgr.ini` - Account manager database
- `alembic-appproxy.ini` - App proxy database

See `.claude/skills/db-migrate/SKILL.md` for details.

## Troubleshooting

### "No BUILD file found"
- Check whether you are in the `tests/` directory → Add a BUILD file with `python_tests()`
- Check whether you are in the `src/` directory → Do not add a BUILD file

### "Import cannot be inferred"
- Ensure the imported module exists
- Check for typos in the import path
- Check whether the module has a proper `__init__.py` if needed

### No interpreter matches `CPython==<version>`
- `.pants.rc` points at another Python version → Follow [Changing the Python version](#changing-the-python-version)

### Lock File Conflicts
- Run `pants generate-lockfiles --resolve=python-default`
- Then run `pants export --resolve=python-default`

### Type Check Errors
- Fix the root cause; do not use `# type: ignore`
- Add proper type annotations
- Use `typing.cast()` for unavoidable cases with justification

For component-specific guidance, see:
- `/local-dev`, `/bai-cli` - Component server and CLI operations
- `/db-migrate` - Database operations
- `tests/AGENTS.md` - Testing guidelines
