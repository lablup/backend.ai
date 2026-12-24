# GitHub Actions: Guardrails

> A workflow and the script it calls sit side by side: `workflows/*.yml`, `scripts/*.sh`, `actions/*/action.yml`.
> The script rules below hold for the repository's `scripts/` too, wherever a workflow calls into it.

## Rules

- **Write a script as a function: arguments in, printed value out.** It must not reach for anything it was not given: no CI variable, no ambient file, no "whatever revision happens to be checked out". A caller that has to arrange the surroundings before the script will behave correctly is the shape to avoid.
- **A script reads no `GITHUB_*` variable.** `$GITHUB_ENV`, `$GITHUB_OUTPUT` and `::notice::` are the workflow's business: the script prints the value, the workflow turns it into whatever CI wants.
- **Keep the deciding half free of effects.** Decide from the arguments, print the decision, and only then act. Anything with side effects takes `--dry-run`, and no script leaves the caller's HEAD, index or worktree moved.
- **A workflow translates its event into arguments: nothing more.** Triggers, permissions, concurrency and wiring belong in the YAML. Once a `run:` grows past a line or two, it belongs in `scripts/<verb>-<object>.sh`.
- **Write a script with decision logic, HTTP calls or JSON processing in Go as `tools/<name>`.** A script that only chains a few commands is `scripts/<verb>-<object>.sh`. Move a shell script to Go once it grows long or takes on a decision.
- **One job per outcome.** Split into separate jobs only where the runner, the permissions or a matrix genuinely differ.
- **Do not re-implement a rule that a script already owns.** Call it.
- **Do not interpolate `${{ }}` into a shell command.** `env:` carries the value safely as far as the shell: from there hand it to the script as a quoted argument (`env: TAG: ${{ github.ref_name }}` → `run: scripts/foo.sh "$TAG"`), so the script never learns the variable's name. A tag name, a branch name and a comment body are all written by someone else.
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
- When two workflows need the same job, move it to a reusable workflow (`workflow_call`). `test.yml` (the full test) is called by `ci.yml` on a push to `v2` and by `release.yml`.
- `vuln.yml` (`go tool govulncheck ./...`) is a reusable workflow: it reports without blocking on a pull request and a push to `v2`, and blocks the build on a release.
- The Go setup is the composite action `go-setup`. The decision on the event and the branch stays in the workflow YAML.
- The pull request gate is `lint`, `build`, `test-short` (`go test -short ./...`), `test-db`, `generate-diff` and `sql-check` (`go test ./internal/store/common/sql/` against a PostgreSQL 16 service container, pull request only; the cache is the one of `generate`, which holds the compiled sqlc tool). `test-db` runs `go test` on every package except `internal/store/common/sql` (which `sql-check` runs) against a PostgreSQL 16 service container, without `-short` and without `-race`. `vuln` reports on a pull request without being in the gate. The race run of the database tests (`test`, `go test -race ./...` against a PostgreSQL 16 service container) runs on a push to `v2` and on a release; it does not run on a pull request or block it. CI does not run `tests/integration/`: they run locally, against a server (`INTEGRATION_ENDPOINT`) or with the servers started in the test on a test database (`TEST_DATABASE_URL`).
- `go generate ./...` also runs `tools/dbschema` (and `go tool sqlc generate` once a query exists; `internal/store/common/sql/AGENTS.md`, "Store generation"). `sqlc vet` and the Seq Scan check of every plan step (`TestVetQueriesNoSeqScan`) are the tests of `internal/store/common/sql`: the `sql-check` job runs them on a pull request, the `test` job on a push to `v2` and a release (`test-db` leaves the package out).
- `test-db`, `sql-check` and `test` run `.github/scripts/disable-database-sync.sh` before the tests: their PostgreSQL is thrown away with the job, so it runs with `fsync` and `full_page_writes` off. `synchronous_commit` stays on: the write position tests need the WAL written at commit.
- `ci.yml` and `test.yml` set `GOFLAGS=-trimpath` so the cache keys do not depend on the checkout path.
- `generate-diff` runs `go generate ./...` and, on a pull request, fails on a difference with `git diff --exit-code`, which blocks the pull request.
- `release.yml` runs on a release tag push (the pattern is a placeholder until the transition). Its `build` job needs `test` and `vuln`, builds each `main` package under `cmd/` for linux amd64 and arm64 with `.github/scripts/build-release.sh`, and uploads them as the `binaries` artifact. The script puts `VERSION` (the tag) and `COMMIT` into the constants of `internal/domain/buildinfo/release.go` with `go build -overlay` (a package variable set by `-ldflags -X` is not allowed); `GET /api/v2/manager/version` and the GraphQL `managerVersion` answer them. It also uploads `api/schema.graphql` and `api/openapi.yaml` as the `schemas` artifact. It does not publish images, create a GitHub release or publish packages.
- The `lint` job runs `go tool lint run`, then `go tool lint fmt` and `git diff --exit-code`. `fmt` is the only check of the files the package loader skips, such as `//go:build ignore` or an OS tag. `go tool lint` is golangci-lint with the analyzers of the code rules built in as the module plugin `bai` (`tools/lint/AGENTS.md`). One run checks every code rule of the root `AGENTS.md`. `go tool golangci-lint` is not a tool of this module; plain `golangci-lint` cannot load `.golangci.yml`.
- The `build` job runs `.github/scripts/check-removed-files.sh` with the file name patterns `ci.yml` passes: it fails when a matching file is in the repository.
- The `build` job runs `go run ./tools/apischema check`: it fails when the schemas merged from `api/graphql`, `api/openapi` and the legacy split files in `api/legacy/{graphql,rest}/v2` are not valid (`api/AGENTS.md`).
- On a pull request the `build` job runs `go run ./tools/doclint check`. The label `allow:one-side-doc` passes `--allow-one-side`: a change to one document of a `.md`/`.ko.md` pair is reported for review instead of failing. The check also fails for a `sources` path of a `KNOWLEDGE.md` that changed while the `KNOWLEDGE.md` and its `.ko.md` did not; the label does not skip it. Adding or removing a label reruns `ci.yml`.
- The `build` job runs `go run ./tools/changelog check`. A release batches `changes/unreleased/` with `go run ./tools/changelog batch <version> --allow-empty` in the `changelog` job and uploads `changes/<version>.md` as the `changelog` artifact. Fragments: `changes/README.md`.
- The `build` job runs `.github/scripts/check-build-tag.sh './tests/integration/...'`: it fails when a Go file under `tests/integration/` lacks the `integration` build tag.
- The Go caches are restored by `actions/go-setup` and saved on a push to `v2` only. A pull request restores and never saves. The conditions on the event and the branch are in the workflow YAML.
  - Module cache (`GOMODCACHE`): key `go-mod-<os>-<hash of go.sum>`, no restore key. The `build` job of `ci.yml` saves it when the exact key was not restored, after `go mod download`. The other jobs only restore it.
  - Build cache (`GOCACHE`): key `go-build-<job>-<os>-<sha>`, restored by the prefix. `go-setup` sets the modification time of the restored files two hours back (`.github/scripts/age-go-cache.sh`). Go refreshes the time of an action entry (`<id>-a`) it uses when it is more than one hour old. `actions/go-build-cache-save` runs `go run ./tools/gocache prune` before the save: it keeps the action entries newer than the marker and the output (`<id>-d`, a file or an executable's directory) each names, and deletes the rest. The saved cache holds the entries of the last run only.
  - `test-db` runs the same command on a pull request and on a push to `v2`, with the cache prefix `test-db`. The Go test result cache is part of the build cache and is shared only between runs with the same flags (`-short`, `-race`), so the push saves it for the pull requests: a pull request runs the packages its change affects and shows the others as `(cached)`, with one exception: a package that opens or stats files of the module is run again, because the checkout's modification times are new on every run. `test-db` saves the cache after a failed test the same way as `test.yml`.
  - `test.yml` saves the build cache when the tests fail (`!cancelled()`) and the job still fails. When the test step did not succeed it passes `min-kept-percent: 30` (0 after a pass): `tools/gocache prune` deletes nothing when fewer than 30 percent of the action entries were used, so a run that ended early does not overwrite a good cache with a thin one, while a run where only some tests fail prunes. The limit is below 50 because a Go version change replaces about half of the entries.
  - The script rules above hold for `tools/gocache`. It prunes the `GOCACHE` its own `go run` writes to; the entries of that run are newer than the marker and stay.
- A push to `v2` where `go generate ./...` changes files opens the pull request `go-generate/v2` with `.github/scripts/open-go-generate-pr.sh`.
- Read the Docs skips the docs build on `v2`: the root `.readthedocs.yaml` exits `183` in `build.commands`, which cancels the build (BAI-1162 restores it).
- `nvd-cve-watch.yml` runs `go run ./tools/cvewatch find` and `notify`. The script rules above hold for that tool. Its run log is public: `notify` prints only the number of CVEs sent, and its errors do not carry the webhook URL.
- The other workflows: `pr-prefix.yml`, `auto-author-assign.yml`, `cancel-superseded.yml` (cancels superseded `ci.yml` runs), `cleanup-pr-caches.yml`, `stale-pr.yml`, `devskim.yml`, `osv-scanner.yml`, `nvd-cve-watch.yml`.
- `osv-scanner.yml` scans `go.mod` for vulnerabilities on a schedule and on pushes to `main` and `v2`. It scans no container image.
- `devskim.yml` runs on a schedule and on pushes to `main` and `v2`.
