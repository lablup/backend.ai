# AI Coding Agent Guidelines

This file holds the AI coding agent rules, the workflow and the skill index of the `v2` branch. `v2` is the branch that rewrites the manager, the agent and the storage proxy in Go, and it is Go only.

## Workflow

Work in the order below. Move to the next step once the step's exit condition holds.

| Step | Do | Skill | Exit condition |
|---|---|---|---|
| 1. Context | Read the `AGENTS.md` of the directory you work in and find the related `KNOWLEDGE.md` | `/knowledge` | The rules and the background that apply are known |
| 2. Design | Write and agree a BEP for a large feature. Skip it for a small change | `/bep-guide` | The BEP is agreed |
| 3. Test scenario agreement | Propose the success, error and boundary scenarios and fix them with the user | `/test-guide` | The scenario list is fixed |
| 4. Implementation | Implement in a worktree on a branch based on `v2` and write a test for each scenario. A test that needs a database uses a local PostgreSQL | `/test-guide`, `/halfstack` | The test of each scenario passes |
| 5. Documents | Reflect the changed rules and background in the documents | `/writing` | The document lint passes |
| 6. Review | Get a review from another session and check each finding. Always do this before the PR. A PR review follows `REVIEW.md` | `/local-review` | The findings are checked and handled |
| 7. Submission | Commit, create the changelog fragment and the PR, and check the CI result | `/submit` | `ci-gate` passes |

## Repository layout

| Path | Content |
|---|---|
| `go.mod` | The single root Go module `github.com/lablup/backend.ai`. The development tools are pinned by the `tool` directive |
| `cmd/<name>/` | One `main` package per deployed binary. No development tool |
| `tools/<name>/` | A development tool. A `main` package of the root module, run with `go run ./tools/<name>` |
| `internal/` | Packages used only inside the module |
| `api/` | API definitions. The existing API contract files are in `api/legacy/{graphql,rest,appproxy}/` |
| `deploy/k8s/` | Install manifests of the Kubernetes cluster requirements (BEP-1099); `scripts/k8s-local.sh` applies them to a local kind cluster |
| `deploy/entrypoint/` | Dockerfile of the entrypoint image of the Kubernetes runtime (the kernel entrypoint and ttyd); `scripts/build-entrypoint-image.sh` builds it |
| `deploy/auth/` | Compose files and test data of the local login verification environment (Keycloak, OpenLDAP, a webhook stub); `scripts/auth-local.sh` starts them |
| `deploy/prometheus/` | Collection settings of the Prometheus agent of a bare-metal installation (BEP-1097) |
| `migrations/` | SQL migration files |
| `sqlc.yaml` | sqlc configuration. `go generate` runs it; see `internal/AGENTS.md` |
| `tests/integration/` | Integration tests |
| `changes/unreleased/` | Changelog fragments (`changes/README.md`) |

- The module is one at the root, so `./...` at the root targets all packages.

## Directory AGENTS.md

Read the `AGENTS.md` of a directory before you work in it.

| Directory | Content |
|---|---|
| `.github/AGENTS.md` | CI workflow and called script rules |
| `docs/architecture/AGENTS.md` | Rules of the architecture guide and its figures |
| `api/AGENTS.md` | API schema sources, commands, code generation and the schema rules |
| `api/graphql/AGENTS.md` | GraphQL resolver rules |
| `internal/AGENTS.md` | Go server layer table, import rules, assembly and the index of the package `AGENTS.md` under `internal/` |
| `migrations/AGENTS.md` | Migration file rules |
| `proposals/AGENTS.md` | BEP writing rules |
| `scripts/AGENTS.md` | Rules for the scripts in `scripts/` |
| `tools/apischema/AGENTS.md` | The rules of `apischema check` |
| `tools/lint/AGENTS.md` | The `go tool lint` command and the code rule analyzers: how to add one |

Where documents go:

- How to work on a component and its layers goes in the checklist of the component's top-level `AGENTS.md`. Name the test or lint that enforces each step.
- A package contract goes in `doc.go`.
- A layer boundary goes in the component `AGENTS.md` and in golangci-lint `depguard`.
- An architecture overview goes in `KNOWLEDGE.md`.
- The structure and the flows of the whole v2 go in `docs/architecture/KNOWLEDGE.md`. Before you change the structure, find the BEP, the `AGENTS.md` and the checks for it in its table.

## Rules

- `go test -short ./...` runs only tests with no external dependency. A test that waits for a database, an external service or real time is skipped under `-short`.
- Do not wait with `time.Sleep` in a `-short` test.
- Put an integration test in `tests/integration/` and add `//go:build integration` at the top of every Go file. CI does not run it. `ci-gate` rejects a file without the tag.
- Do not use a blank import (`import _ "pkg"`), `func init()`, a package-level `var` or `//go:embed`.
  - This holds in every Go file, a main package and a test file included, with or without a comment. Generated files are out of scope.
  - Exception: an `Err` sentinel made with `errors.New` or `fmt.Errorf`.
  - Exception: a `//go:embed` variable in the `migrations` package.
  - `var _ I = ...` is not an exception.
  - Build a regexp, a map or a table in a function or in `main` and pass it down.
  - `go tool lint run` enforces it: golangci-lint `gochecknoinits` for `func init()`, `depguard` for an import of `embed` outside the `migrations` directory (a `//go:embed` needs it), and the `devflow` analyzers `blankimport` and `packagevar` for the rest.
- Release a resource only in a `defer`, directly or inside a deferred function literal: `Unlock`, `RUnlock`, `Close`, `Rollback`, `Release` and a cancel function from `context.WithCancel`, `WithTimeout`, `WithDeadline` or `WithCancelCause`.
  - Follow `Lock` or `RLock` immediately with `defer` of the unlock on the same receiver.
  - Follow a cancel function immediately with `defer cancel()`, unless the function returns it or stores it in a field.
  - Exception: a method named `Close` or `Stop` releases the fields of its own receiver without `defer`.
  - Exception: a function literal passed to `Cleanup` counts as deferred.
  - When only a part of a function holds a resource, move that part into its own method or function.
  - The `devflow` analyzer `deferrelease` enforces it, and golangci-lint `bodyclose` and `rowserrcheck` cover HTTP bodies and `database/sql` rows.
- Start a goroutine only through `internal/routine`, never with `go`, `sync.WaitGroup.Go` or `errgroup`.
  - Call `g.Go(r)`, then `g.Wait()`. `r` implements `routine.Routine` (`Name() string`, `Run(ctx context.Context) error`).
  - Only these import it: binary assembly (`internal/manager/app`, `internal/worker/app`, `internal/storageproxy/app`, `internal/kernelentrypoint/app`),
    the reconcile and runtime base packages, `internal/worker/environment` and `internal/worker/kubernetesenv` (which run the watch of an environment on every worker and its maintenance under its lease), and `internal/clients`.
  - The `devflow` analyzer `goroutine` and `depguard` enforce it; test files may start goroutines.
- A tunable value is an `Options` field, not a const.
- A function returns at most two values, or three only as `(T, bool, error)`. The `devflow` analyzer `resultcount` enforces it.
- A function takes at most four parameters, `ctx` included; group more into a struct. golangci-lint `revive` `argument-limit` enforces it, and the gqlgen resolver packages are excluded by path.
- Call `errors.Is`, `errors.As`, `errors.AsType` and `errcode.KindOf` only in the boundary packages and in test files; other code wraps and returns.
  - The boundary packages: the store's `TranslateError`, the errcode mapping to a response and `api/middleware`, `internal/routine`, the `app` entry points, `tools/`.
  - golangci-lint `forbidigo` enforces it, and the `exclusions.rules` with the text `error boundaries` in `.golangci.yml` list the boundaries.
- Make a name type of `internal/domain/entity` or of a subpackage `internal/domain/entity/<entity>` (a type with `KeyName`, `DomainName`) from a string only with its `Parse<Name>` function, or from a constant (a string literal or a `const`).
  - The `bai` analyzer `nameconversion` rejects any other conversion, a test file included.
- Do not write `any` or `interface{}` (an interface with no method and no type set) in the non-test code of `internal/` and `cmd/`.
  - This covers a field, parameter, result, variable, map, slice, type alias, type argument, type assertion and conversion.
  - Exception: a generic constraint (`[T any]`).
  - Exception: a method `Scan(any) error` (`sql.Scanner`).
  - Exception: the directories of `anyuse.allow` in `.golangci.yml`, which lists where an external API requires `any` with the reason.
    - They are the pgx arguments and scan targets, the gqlgen extensions and recover function, the validator input and the arguments of the oapi-codegen and gqlgen middleware.
  - `internal/domain/**`, `store/api/<entity>`, `store/worker/<entity>` and the api package of an entity are never listed in `anyuse.allow`.
  - Generated files are out of scope. The `devflow` analyzer `anyuse` enforces it.
- A new row's id comes from the database default `uuid_generate_v7()` via `RETURNING`. Go code that must create an id uses `uuid.NewV7()`. golangci-lint `forbidigo` rejects `uuid.New`, `uuid.NewRandom`, `uuid.NewString` and `uuid.NewRandomFromReader`.
- Do not use `SELECT *`, an `INSERT` without a column list or `COPY` in SQL.
- A package depends on `migrations`, directly or through other packages, its test files included, only with an entry and a reason in `tools/migrationdeps/allowed.go`.
  - Check every dependency with `go run ./tools/migrationdeps`; it prints the import path of one that has no entry. The depguard rule `migrations` rejects a direct import. CI (`build` job) runs the command.
  - `tools/migrationdeps` is an exception to the rule against a separate check command: a linter sees direct imports only.
- Do not add an alembic migration to main.
- Do not bypass a hook with `--no-verify`.
- A switch and a map literal over an enum type of this repository handle every value of the type; a `default` does not stand in for a missing value. golangci-lint `exhaustive` checks it (`schema.Table` and `rbac.Permission` are ignored, and so is `tools/`).
- Fix a lint warning and a type error; do not suppress it. Do not use `//nolint`.
  - Exception: a false report of a linter. Write the linter name and the reason on the same line (`//nolint:<linter> // <why it is false>`).
  - `nolintlint` checks the name and the reason; review decides whether the report is false.
- Add a new code rule as a setting of an existing golangci-lint linter first (`forbidigo` for a function or a type, `depguard` for an import, and so on). Add an analyzer only when no linter expresses it (`tools/lint/AGENTS.md`). Do not create a separate check command or script.
- Before you implement something yourself, check the standard library, the libraries in `go.mod` and the support the repository already has. Write in the PR description why you implemented it yourself.

## Relation to `main`

- `main` takes only bug fixes. A bug-fix PR on `main` that changes the manager, the agent or the storage proxy carries the label `require:v2-port`, and the same fix is applied to the Go code on `v2`.
- `v2` is not synchronized with `main`.

## Skill index

| Skill | Use when |
|---|---|
| `/knowledge` | Finding or writing background knowledge (`KNOWLEDGE.md`) |
| `/bep-guide` | Designing a feature or writing a BEP |
| `/test-guide` | Agreeing test scenarios and writing or running unit, `-short`, `dbtest.New` and integration tests |
| `/halfstack` | Starting the PostgreSQL for local database tests |
| `/writing` | Writing or changing a document (`AGENTS.md`, `KNOWLEDGE.md`, BEP, skill, README, PR description, long code comment) |
| `/local-review` | A review from another session is needed before opening a PR |
| `/submit` | Committing, creating the changelog fragment and the PR, and checking the CI result |

Skill source: `.claude/skills/{name}/SKILL.md`
