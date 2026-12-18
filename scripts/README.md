# `scripts/`

An index of the top-level scripts, arranged by **when they run** rather than by what
they are about. Each row names its **caller**: a person, or the workflow / hook that
runs it automatically.

`.github/scripts/` holds the scripts that only GitHub Actions calls; they are listed
in the same tables. For the rules on keeping this index current, see `AGENTS.md` in
this directory.

## Installing the git hooks

Run one of these once per clone, from the repository root.

| Method | Command | Effect |
|---|---|---|
| Hooks path | `git config core.hooksPath scripts` | git runs the hooks in `scripts/` (`pre-commit` and `pre-push`) in place of the ones in `.git/hooks/` |
| Symlink | `ln -s "$PWD/scripts/pre-commit" "$(git rev-parse --git-path hooks)/pre-commit"`, and the same for `pre-push` | The other hooks in `.git/hooks/` keep running |

## Commit

| Script | What it does | Called by |
|---|---|---|
| `pre-commit` | The git hook: calls `pre-commit.sh` | auto: git, once installed |
| `pre-commit.sh` | Runs `go tool lint fmt` and `run --fast-only --new-from-rev HEAD` when a `.go` file is staged, `go run ./tools/changelog check` when a file in `changes/unreleased/` is staged, and `go run ./tools/doclint check --staged` on every commit that is not a merge | auto: `pre-commit` |

On a merge commit `pre-commit.sh` skips the document check: the pull request CI of each parent checks its documents.

## Push

| Script | What it does | Called by |
|---|---|---|
| `pre-push` | The git hook: calls `pre-push.sh` | auto: git, once installed |
| `pre-push.sh` | When the pushed branch is the checked-out one, runs `go run ./tools/doclint check --base origin/v2` (the check of the `build` job of `ci.yml`) and `go run ./tools/apischema check`. Fails when a tracked file has an uncommitted change, or when an untracked file that `.gitignore` does not list is in a path the checks read (`*.md`, `doclint.yaml`, `glossary/registry/`, `api/`; the list is `CHECKED_PATHS` in the script), because both read the working tree. The base check also fails when a `sources` path of a `KNOWLEDGE.md` changed without the `KNOWLEDGE.md` and its `.ko.md` (`ALLOW_ONE_SIDE` does not skip it). Skips a branch deletion and a tag. `ALLOW_ONE_SIDE=true` stands for the `allow:one-side-doc` label | auto: `pre-push` |

## Schema change

| Script | What it does | Called by |
|---|---|---|
| `check-webui-relay.sh` | Compiles the WebUI queries (`--ref`, default `v2`) with the WebUI's `relay-compiler` against the schema `go run ./tools/apischema relay-schema` writes | a person, when a schema changes (`api/AGENTS.md`) |

## Local development

| Script | What it does | Called by |
|---|---|---|
| `k8s-local.sh` | `up` creates a local kind cluster (Kubernetes 1.37, Workload API and gang scheduling) and installs `deploy/k8s/` (kernel namespace, ServiceAccount, Role and ClusterRole of BEP-1099, a ReadWriteMany volume on a host directory, and a fake GPU: the example DRA driver of `deploy/k8s/local/dra-example-driver.yaml` with one device of 80Gi memory that allows multiple allocations, so a session of `cuda.mem` runs without a GPU) and labels the node `backend.ai/node-pool=kernel`, the node pool label of the runtime. `down` deletes the cluster, its kubeconfig and the volume directory it made (a directory with other files is kept). `env` prints the kube API address, the CA certificate and a ServiceAccount token. `proxy-up` builds and starts a Storage Proxy (BEP-1100, the api and the worker, as the current user) whose volume root is the host directory the PV of the volume points to, `proxy-down` stops it and deletes its files, `proxy-env` prints its address, id, tokens, worker key and the volume directory, and `env` prints them after `proxy-up` | a person, to run the v2 Kubernetes runtime and its vfolders locally |

## Pull-request CI

| Script | What it does | Called by |
|---|---|---|
| `.github/scripts/check-removed-files.sh` | Fails when a file matching one of the given name patterns is in the repository | auto: `ci.yml` |
| `.github/scripts/check-build-tag.sh` | Fails when a Go file of the given packages is in the default build, that is, lacks the build tag | auto: `ci.yml` |
| `.github/scripts/open-go-generate-pr.sh` | Opens a `skip:changelog` pull request with the files `go generate ./...` changed on a push to `v2` | auto: `ci.yml` |
| `.github/scripts/cancel-superseded-runs.sh` | Cancels the workflow runs that a newer push to the same branch superseded | auto: `cancel-superseded.yml` |
| `.github/scripts/delete-ref-caches.sh` | Deletes every cache entry under a ref, such as a closed pull request's | auto: `cleanup-pr-caches.yml` |

## Release

| Script | What it does | Called by |
|---|---|---|
| `.github/scripts/build-release.sh` | Builds every `main` package under `cmd/` for linux amd64 and arm64 | auto: `release.yml` |
