# GitHub Actions: Guardrails

> A workflow and the script it calls sit side by side: `workflows/*.yml`, `scripts/*.sh`, `actions/*/action.yml`.
> The script rules below hold for the repository's `scripts/` too, wherever a workflow calls into it.

## Rules

- **Write a script as a function: arguments in, printed value out.** It must not reach for anything it was not given: no CI variable, no ambient file, no "whatever revision happens to be checked out". A caller that has to arrange the surroundings before the script will behave correctly is the shape to avoid.
- **A script reads no `GITHUB_*` variable.** `$GITHUB_ENV`, `$GITHUB_OUTPUT` and `::notice::` are the workflow's business: the script prints the value, the workflow turns it into whatever CI wants.
- **Keep the deciding half free of effects.** Decide from the arguments, print the decision, and only then act. Anything with side effects takes `--dry-run`, and no script leaves the caller's HEAD, index or worktree moved.
- **A workflow translates its event into arguments: nothing more.** Triggers, permissions, concurrency and wiring belong in the YAML. Once a `run:` grows past a line or two, it belongs in `scripts/<verb>-<object>.sh`.
- **One job per outcome.** Split into separate jobs only where the runner, the permissions or a matrix genuinely differ.
- **Do not re-implement a rule that a script already owns**: version parsing, changelog file names, the maintained-version registry. Call it.
- **Do not interpolate `${{ }}` into a shell command.** `env:` carries the value safely as far as the shell: from there hand it to the script as a quoted argument (`env: TAG: ${{ github.ref_name }}` → `run: scripts/foo.py "$TAG"`), so the script never learns the variable's name. A tag name, a branch name and a comment body are all written by someone else.
- **Pin a third-party action to a commit SHA with a `# vN` comment beside it.** `actions/*` may use a major tag.
- **Do not set `lfs: true` on `actions/checkout`.** `.lfsconfig` excludes every LFS file from the checkout, so the option downloads the objects and still leaves pointer files. A job that needs the LFS files runs `git lfs pull --exclude=""` after the checkout.
- **A job that runs after a failed `needs` job uses `!cancelled()`, not `always()`.** With `always()` it also runs in a run that `concurrency` cancelled and reports a failure.
- **Set up Python with `./.github/actions/uv-python`, not `actions/setup-python`.** It puts the uv-managed CPython of `pants.toml` on `PATH` as `python` and `python3`; install packages into it with `uv pip install`, not `pip install`.

## Typecheck

- `ci-typecheck.yml` installs `ty` from the `typecheck` dependency group of `pyproject.toml` and runs it over the whole tree that `[tool.ty.src]` of `pyproject.toml` selects, against the venv of the `python-venv` action. It does not depend on the target plan.
- A Pants source root `ty` needs goes in `[tool.ty.environment] root` of `pyproject.toml`.
- The `typecheck` group of `pyproject.toml` and `Ty.default_version` of `tools/pants-plugins/ty_check/register.py` (`pants check`) pin the same ty version.

## Where a decision goes

| In the workflow | In the script |
|-----------------|---------------|
| Which event runs it, and the filters on that event | What to do about it |
| Permissions, `concurrency`, secrets, runner | Every branch, comparison and early exit |
| Event context → arguments (`${{ github.ref_name }}` → `"$TAG"`) | Reading the repository, calling `git` / `gh` / `scripts/*` |
| Turning a printed value into `$GITHUB_ENV` / `$GITHUB_OUTPUT` | Printing that value |

A script whose decision cannot be reproduced by running it by hand is in the wrong shape.

Worked examples: `scripts/sync-changelog-to-main.sh` (arguments, `--dry-run`, plain output) and `scripts/update-maintained-versions.sh` (arguments, in-place rewrite, `TODAY=` to pin the clock).

## CI target plan

`scripts/plan-ci-targets.py` (job `plan-targets` of `ci.yml`) plans the targets of each test suite without Pants. Its docstring holds the selection rules.

- The changed files are `git diff --name-only <base-ref>`; the dependents come from `ruff analyze graph --direction dependents` (`RUFF_GRAPH_VERSION`) over `src`, `tests` and `stubs`; the `.pyi` files of `stubs/` are graph nodes. ruff runs with `--isolated` so the `extend-exclude` of `pyproject.toml` does not drop directories; the script fails when the graph nodes differ from `git ls-files src tests stubs` (`.py`, `.pyi`)
- The graph gets three edges Pants adds to import inference: a non-empty `__init__.py` to the modules under it, a `conftest.py` to the tests under it, and a `src/` or `tests/` BUILD `dependencies` entry (also one in an `overrides` entry, for the files it names) to the files of the target listing it. An entry naming a target by address reaches the target's files in two steps, as it does in Pants.
- `python.lock`, `python.lock.metadata`, a `BUILD` under `src/` changed: full run. Any other file under `src/` or `tests/` that is not `.py`, `.md` or `.rst` changed (a `BUILD` under `tests/` included): the `.py` files of its directory count as changed.
- The script reads the `python_tests`, `python_test_utils` and `python_sources` calls of the `src/` and `tests/` BUILD files itself and fails on a BUILD it cannot read or on a test file two `python_tests` own.
- `unit.<k>.txt` and `component.<k>.txt` list the file paths of shard `k` for pytest (`ci-pytest.yml`); `integration.txt` and `scenario.txt` list Pants addresses (`ci-test.yml`, `ci-test-scenario.yml`).
- `unit` and `component` have at most 3 shards (one per 40 and 20 tests). With `--durations` (`test-durations.json`, restored by `plan-targets`) the files are assigned longest first, each to the shard with the smallest total; a file the record lacks counts as the suite's mean, and without a record every file counts as 1 second. The files of shard `k` go to `<suite>.<k>.txt`. `integration` and `scenario` use `crc32(address) % N`.
- A run is a full run (every target) for a tag, a release PR, a push to a version branch (`YY.S`) and a PR whose base is one. `detect-changes` decides it as its output `full-run`.

## Pytest suites

`ci-pytest.yml` runs `unit` and `component` with `scripts/run-pytest-shard.py` in the venv of `actions/python-venv`, without Pants.

- The script runs the files of `--list` (`<suite>.<k>.txt`) with `--workers` pytest processes side by side, each with its own `BACKEND_TEST_EXEC_SLOT`. Both suites run batches of files (`workers` * 2 of them).
- `PYTHONPATH` is the `[tool.ty.environment] root` entries of `pyproject.toml` except `stubs` and `.`, then the repository root. A source root is added in `pants.toml` and `[tool.ty.environment] root` only.
- The pytest options follow `[test]` in `pants.toml`: `--timeout=180`, `--reruns=1`.
- Each process writes a junit report, uploaded as the artifact `junit-<suite>-<job index>`. The script writes the totals and the failed tests to the job summary and prints an `::error` annotation for each failed test.

## v2 database tests

- `v2-test-db.yml` runs `go test -count=1 -timeout 30m ./...` on a checkout of `v2` once a day and on `workflow_dispatch`. It saves no cache.
  - `workflow_dispatch` can choose the branch, the packages, the race check and the repeats; with the defaults it runs the same command.
  - `cache-mode: read`: a chosen branch runs in the Actions cache scope of `main`, so no run saves a cache.
- Its service, preparation steps and environment variables follow the `test-db` job of `ci.yml` on `v2`. Change them together.

## v2 full check

- `v2-full-check.yml` runs the lint, `go test -timeout 30m ./...` and `go test -race -timeout 20m ./...` on one commit of `v2`: the newest one every 3 hours, or a chosen one on `workflow_dispatch`. It saves no cache.
- `scripts/plan-v2-full-check.sh` chooses the commit, rejects one that is not on `v2` and skips a scheduled run whose commit was checked; its header holds the rule. A run started by hand and a re-run check in either case.
- The checked commit is in the job names (`lint v2@<sha>`, `test v2@<sha>`, `race v2@<sha>`) and in the run summary; the run name `v2-full-check v2@<sha>` holds an unchecked input. Other tools read these names. The steps follow the `lint` job of `ci.yml` and `test.yml` on `v2`. Change them together.

## Test durations

- `test-record.yml` runs every `unit` and `component` test on each push to main (`plan-ci-targets.py --full-run`, then `ci-pytest.yml`), sums the testcase `time` of each file from the junit reports with `scripts/compute-test-durations.py`, and saves `test-durations.json` (`{"<suite>": {"<path>": <seconds>}}`) as `test-durations-main-<sha>`. The older `test-durations-main-*` entries are deleted. A failed test fails the run after the save.
- `plan-targets` of `ci.yml` restores the newest `test-durations-main-*` and passes it to `plan-ci-targets.py --durations`. Only a push to main saves it.
