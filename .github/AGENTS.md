# GitHub Actions: Guardrails

> A workflow and the script it calls sit side by side: `workflows/*.yml`, `scripts/*.sh`, `actions/*/action.yml`.
> The script rules below hold for the repository's `scripts/` too, wherever a workflow calls into it.

## Rules

- **Write a script as a function: arguments in, printed value out.**
  - It must not reach for anything it was not given: no CI variable, no ambient file, no "whatever revision happens to be checked out".
  - Do not write a script whose caller has to arrange the surroundings before it behaves correctly.
- **A script reads no `GITHUB_*` variable.** `$GITHUB_ENV`, `$GITHUB_OUTPUT` and `::notice::` are the workflow's business: the script prints the value, the workflow turns it into whatever CI wants.
- **Keep the deciding half free of effects.** Decide from the arguments, print the decision, and only then act. Anything with side effects takes `--dry-run`, and no script leaves the caller's HEAD, index or worktree moved.
- **A workflow translates its event into arguments: nothing more.** Triggers, permissions, concurrency and wiring belong in the YAML. Once a `run:` grows past a line or two, it belongs in `scripts/<verb>-<object>.sh`.
- **Write a script with decision logic, HTTP calls or JSON processing in Go as `tools/<name>`.** A script that only chains a few commands is `scripts/<verb>-<object>.sh`. Move a shell script to Go once it grows long or takes on a decision.
- **One job per outcome.** Split into separate jobs only where the runner, the permissions or a matrix genuinely differ.
- **Do not re-implement a rule that a script already owns.** Call it.
- **Do not interpolate `${{ }}` into a shell command.**
  - `env:` carries the value safely as far as the shell. From there hand it to the script as a quoted argument, so the script never learns the variable's name (`env: TAG: ${{ github.ref_name }}` → `run: scripts/foo.sh "$TAG"`).
  - A tag name, a branch name and a comment body are all written by someone else.
- **Pin every action outside this repository to a commit SHA with a `# vN` comment beside it.**
- **Set `persist-credentials: false` on every `actions/checkout`.** A step that pushes uses the `GH_TOKEN` of that step with `gh auth setup-git`.

## Where a decision goes

| In the workflow | In the script |
|-----------------|---------------|
| Which event runs it, and the filters on that event | What to do about it |
| Permissions, `concurrency`, secrets, runner | Every branch, comparison and early exit |
| Event context → arguments (`${{ github.ref_name }}` → `"$TAG"`) | Reading the repository, calling `git` / `gh` / `scripts/*` |
| Turning a printed value into `$GITHUB_ENV` / `$GITHUB_OUTPUT` | Printing that value |

A script whose decision cannot be reproduced by running it by hand is in the wrong shape.

## CI (`v2`)

- `ci.yml` runs on pull requests into and pushes to `v2`. The Python workflows are deleted on `v2`; a `pull_request` event runs the workflow files of the merge commit, so `main` keeps its own.
- Put the jobs of one trigger and purpose in one workflow file: the checks of a pull request and a push to `v2` in `ci.yml`, a tag release in `release.yml`.
- The required check is one status-collecting job, `ci-gate` (`if: always()`). Do not put a `paths` filter on a workflow that holds a required check.
- When two workflows need the same job, move it to a reusable workflow (`workflow_call`). `vuln.yml` is called by `ci.yml` and `release.yml`.
- `test.yml` (the full test with `-race`) is called by `release.yml`.
- `vuln.yml` (`go tool govulncheck ./...`) is a reusable workflow: it reports without blocking on a pull request and a push to `v2`, and blocks the build on a release.
- The Go setup is the composite action `go-setup`. The decision on the event and the branch stays in the workflow YAML.
- The pull request gate is `docs-only`, `lint`, `build`, `test-short`, `test-db`, `generate-diff` and `sql-check`. `vuln` reports on a pull request without being in the gate.
- `docs-only` runs `go run ./tools/docsonly` on a pull request: 'true' when every changed path against the base, a rename's old path included, is under `proposals/` or `changes/unreleased/` and is not a Go file.
  - `test-db` is skipped on 'true' and runs otherwise. It always runs on a push to `v2`, which saves the cache.
  - `ci-gate` accepts a skipped `test-db` only when `docs-only` succeeded with 'true'. A failed or cancelled `docs-only` and any value but 'true' or 'false' fail it.
- `test-short` runs the tests with `-short`.
  - A push to `v2` runs `go test -short ./...`.
  - A pull request runs what `go run ./tools/prtests short HEAD` prints:
    - The packages with a changed file in their directory, by the rules of `test-db` below for documents, `testdata`, `internal/sqlgen`, deleted packages and importers.
    - The tests of the tables of `tools/prtests/inputs.go`, which read files or compare code outside their package.
    - Not `internal/store/common/sql`: `sql-check` runs all of its tests on every pull request, without `-short` and with a database.
  - A change of `go.mod`, `go.sum`, `ci.yml`, `.github/actions`, `.github/scripts` or a file of `tools/prtests` that is not a document, a changed, renamed or deleted migration
    and a base that cannot be compared run every package but `internal/store/common/sql`.
  - The step fails when `tools/prtests` fails or prints nothing, and when any of its `go test` runs fails.
  - A new test that compares a list or a constant of another package goes in `comparingTests`: no check finds it.
    A test that reads a file outside its package goes in `comparingTests` or `pathInputs`, and `TestEveryOutsideReadIsListed` fails without it.
- `test-db` runs the tests without `-short` and without `-race`.
  - A push to `v2` runs every package but `internal/store/common/sql`.
  - A pull request runs what `go run ./tools/prtests HEAD` prints: one line per `go test` run, with the same flags and environment as the push so the saved results are used.
  - It runs only the packages with a changed file in their directory, documents aside; a change below `testdata` or `internal/sqlgen` is one of the package that holds it.
    A package that imports a changed one does not run, a deleted package is left out, and with nothing to run the step runs no test (`xargs -r`).
  - `internal/worker/app`, `internal/manager/app` and `tools/v1db` run with `-run` the tests of their changed test files and of the files that use what these declare.
    They run every test when a test file is deleted, the `TestMain` of a changed one is there, or a file that is not Go is changed.
  - A change of `go.mod`, `go.sum` or of a file below `internal/dbtest` that is not a test runs every package whose tests depend on `internal/dbtest/testdb`, those three aside.
  - `internal/store/common/migrate` runs only when the pull request changes a migration, its tests or what they run with, and then with `-run` when the migrations are all new.
    - What they run with is also what they read: `seeds/manager/`, `migrations/docs/upgrade.md`, the metric preset testdata and `internal/domain/recipe` (`aroundTheTests` of `tools/prtests`).
  - A new migration also runs `internal/dbtest/templatedb`.
  - What a pull request does not run shows on the push to `v2`.
  - A changed, renamed or deleted migration, and a base that cannot be compared, run everything a push runs.
  - A new migration without a test `TestMigration<number>...` fails `test-db`, and so `ci-gate`, whatever else runs; a renumbered one is new.
- `ci.yml` runs no test with `-race`, on a pull request or on a push to `v2`.
  - `v2-full-check.yml`, on `main`, runs the lint, the full test and the race check on the newest commit of `v2` every 3 hours, unless that commit was already checked.
  - A release runs the race check in `test.yml`.
- CI does not run `tests/integration/`: they run locally, against a server (`INTEGRATION_ENDPOINT`) or with the servers started in the test on a test database (`TEST_DATABASE_URL`).
- `go generate ./...` also runs `tools/dbschema` and `go tool sqlc generate` (`internal/store/common/sql/AGENTS.md`, "Store generation").
- `sqlc vet` and the Seq Scan check of every plan step (`TestVetQueriesNoSeqScan`) are tests of `internal/store/common/sql`.
  - The `sql-check` job runs them on a pull request and on a push to `v2`, `test.yml` on a release. `test-db` leaves the package out.
- `test-db`, `sql-check` and `test` run `.github/scripts/disable-database-sync.sh` before the tests: their PostgreSQL is thrown away with the job, so it runs with `fsync` and `full_page_writes` off.
  - `synchronous_commit` stays on: the write position tests need the WAL written at commit.
- `ci.yml` and `test.yml` set `GOFLAGS=-trimpath` so the cache keys do not depend on the checkout path.
- `generate-diff` runs `go generate ./...` on a pull request and on a push to `v2`, and fails when a file differs from the commit, a new file included. The failure blocks a pull request.
  - A push saves the Go build cache after a difference too.
- `release.yml` runs on a release tag push (the pattern is a placeholder until the transition).
- A release build puts the version and the commit into the binaries with `go build -overlay` (`.github/scripts/build-release.sh`). A package variable set by `-ldflags -X` is not allowed.
- The `lint` job runs `go tool devflow lint-config`: it compares `.golangci.yml` with the shared rules of devflow.
- `go tool lint run` checks the code rules: it is golangci-lint with the analyzers of the code rules built in as the module plugins `bai` and `devflow` (`tools/lint/AGENTS.md`).
  - `go tool golangci-lint` is not a tool of this module; plain `golangci-lint` cannot load `.golangci.yml`.
- `go tool lint fmt` is the only check of the files the package loader skips, such as `//go:build ignore` or an OS tag.
- The `build` job runs `.github/scripts/check-removed-files.sh` with the file name patterns `ci.yml` passes: it fails when a matching file is in the repository.
- The `build` job runs `go run ./tools/apischema check`: it fails when the schemas merged from `api/graphql`, `api/openapi` and the legacy split files in `api/legacy/{graphql,rest}/v2` are not valid (`api/AGENTS.md`).
- The `build` job runs `go run ./tools/migrationdeps`: it fails when a package depends on `migrations` without an entry in `tools/migrationdeps/allowed.go`, or when an entry is no longer needed.
  - It is a CI step and not a test, because a saved test result can miss a changed dependency.
- On a pull request the `build` job runs `go run ./tools/doclint check`.
  - The label `allow:one-side-doc` passes `--allow-one-side`: a change to one document of a `.md`/`.ko.md` pair is reported for review instead of failing. Adding or removing a label reruns `ci.yml`.
  - The check also fails for a `sources` path of a `KNOWLEDGE.md` that changed while the `KNOWLEDGE.md` and its `.ko.md` did not; the label does not skip it.
- The `build` job runs `go run ./tools/changelog check`. A release batches `changes/unreleased/` with `go run ./tools/changelog batch <version> --allow-empty` in the `changelog` job and uploads `changes/<version>.md` as the `changelog` artifact. Fragments: `changes/README.md`.
- The `build` job runs `.github/scripts/check-build-tag.sh './tests/integration/...'`: it fails when a Go file under `tests/integration/` lacks the `integration` build tag.
- The Go caches are restored by `actions/go-setup` and saved on a push to `v2` only. A pull request restores and never saves. The conditions on the event and the branch are in the workflow YAML.
  - Module cache (`GOMODCACHE`): key `go-mod-<os>-<hash of go.sum>`, no restore key. The `build` job of `ci.yml` saves it when the exact key was not restored, after `go mod download`. The other jobs only restore it.
  - Build cache (`GOCACHE`): `actions/go-build-cache-save` deletes the entries the run did not use (`tools/gocache`) before the save, so the saved cache holds the entries of the last run only.
    - After a test step that did not succeed, `test-db` deletes nothing when fewer than 30 percent of the action entries were used.
  - The Go test result cache is part of the build cache and is shared only between runs with the same flags (`-short`, `-race`).
  - `test-db` runs `go test` with the same flags on a pull request and on a push to `v2`, so a package a pull request picks whose inputs did not change shows `(cached)`.
  - A picked package that opens or stats files of the module runs again on a pull request: the checkout's modification times are new on every run.
  - The script rules above hold for `tools/gocache`. It prunes the `GOCACHE` its own `go run` writes to; the entries of that run are newer than the marker and stay.
  - golangci-lint result cache (`GOLANGCI_LINT_CACHE`): the `lint` job of `ci.yml` alone restores it, and saves it on a push to `v2`.
    - Key: `golangci-lint-<os>-<hash>-<commit>`, restore key `golangci-lint-<os>-<hash>-`.
    - `<hash>` is two hashes: `.golangci.yml` without `linters.exclusions` (`go run ./tools/lintcachekey`), then the files
      `tools/lint/**`, `tools/internal/codemap/**`, `docs/architecture/code/**`, `go.mod` and `go.sum`.
    - golangci-lint (v2.16.0) saves a package's issues before `linters.exclusions`: a change to them reuses the cache.
    - golangci-lint's own key (v2.16.0) has these, and does not see the code of the analyzers:
      - its version with the hash of the code structure data;
      - `linters.settings`, the build tags, `GOOS`, `GOARCH`, `CGO_ENABLED` and `go.mod`;
      - the files of the package and its imports.
    - A repository package that `tools/lint` newly imports goes in the hash.
    - The entries the run did not use are deleted before the save (`age-go-cache.sh`, `tools/gocache`).
- Read the Docs skips the docs build on `v2`: the root `.readthedocs.yaml` exits `183` in `build.commands`, which cancels the build (BAI-1162 restores it).
- `nvd-cve-watch.yml` runs `go run ./tools/cvewatch find` and `notify`. The script rules above hold for that tool. Its run log is public: `notify` prints only the number of CVEs sent, and its errors do not carry the webhook URL.
- The other workflows: `pr-prefix.yml`, `auto-author-assign.yml`, `cancel-superseded.yml` (cancels superseded `ci.yml` runs), `cleanup-pr-caches.yml`, `stale-pr.yml`, `devskim.yml`, `osv-scanner.yml`, `nvd-cve-watch.yml`.
- `osv-scanner.yml` scans `go.mod` for vulnerabilities on a schedule and on pushes to `main` and `v2`. It scans no container image.
- `devskim.yml` runs on a schedule and on pushes to `main` and `v2`.
