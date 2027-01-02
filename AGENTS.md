# AI Coding Agent Guidelines

`v2` is the branch that rewrites the manager, the agent and the storage proxy in Go. It is Go only.

## Workflow

Work in the order below. Move to the next step once the step's exit condition holds.

| Step | Do | Skill | Exit condition |
|---|---|---|---|
| 1. Context | Read the `AGENTS.md` of your directory and the related `KNOWLEDGE.md` | `/knowledge` | Rules and background known |
| 2. Design | Write and agree a BEP for a large feature. Skip it for a small change | `/bep-guide` | BEP agreed |
| 3. Test scenario agreement | Propose success, error and boundary scenarios and fix them with the user | `/test-guide` | List fixed |
| 4. Implementation | Implement in a worktree on a branch from `v2`, a test per scenario. Use a local PostgreSQL | `/test-guide`, `/halfstack` | Scenario tests pass |
| 5. Documents | Reflect the changed rules and background in the documents | `/writing` | Document lint passes |
| 6. Review | Before the PR, get a review from another session and check each finding. PR reviews follow `REVIEW.md` | `/local-review` | Findings handled |
| 7. Submission | Commit, create the changelog fragment and the PR, and check the CI result | `/submit` | `ci-gate` passes |

## Repository layout

One Go module at the root, `github.com/lablup/backend.ai`: `./...` at the root targets all packages.

| Path | Content |
|---|---|
| `go.mod` | The root module. The `tool` directive pins the development tools |
| `cmd/<name>/` | One `main` package per deployed binary. No development tool |
| `tools/<name>/` | A development tool, run with `go run ./tools/<name>` |
| `internal/` | Packages used only inside the module |
| `api/` | API definitions. The existing API contracts are in `api/legacy/` |
| `deploy/k8s/` | Manifests of the Kubernetes cluster requirements (BEP-1099), `scripts/k8s-local.sh` |
| `deploy/entrypoint/` | Dockerfile of the entrypoint image, `scripts/build-entrypoint-image.sh` |
| `deploy/auth/` | Local login verification environment, `scripts/auth-local.sh` |
| `deploy/prometheus/` | Prometheus agent settings of a bare-metal installation (BEP-1097) |
| `migrations/` | SQL migration files |
| `sqlc.yaml` | sqlc configuration, run by `go generate` |
| `tests/integration/` | Integration tests |
| `changes/unreleased/` | Changelog fragments (`changes/README.md`) |

## Directory AGENTS.md

Read the `AGENTS.md` of a directory before you work in it.

| Directory | Content |
|---|---|
| `.github/AGENTS.md` | CI workflow and called scripts |
| `docs/architecture/AGENTS.md` | Architecture guide and its figures |
| `api/AGENTS.md` | API schema sources, commands, code generation and schema rules |
| `api/graphql/AGENTS.md` | GraphQL resolvers |
| `internal/AGENTS.md` | Layers, imports, assembly and the package `AGENTS.md` under `internal/` |
| `migrations/AGENTS.md` | Migration files |
| `proposals/AGENTS.md` | BEP writing |
| `scripts/AGENTS.md` | Scripts in `scripts/` |
| `tools/apischema/AGENTS.md` | Rules of `apischema check` |
| `tools/lint/AGENTS.md` | `go tool lint` and how to add an analyzer |

## Where documents go

- How to work on a component and its layers: a checklist in its top-level `AGENTS.md`.
- Name the test or lint that enforces each step of the checklist.
- A package contract goes in `doc.go`. A layer boundary goes in the component `AGENTS.md` and `depguard`.
- An architecture overview goes in `KNOWLEDGE.md`.
- The structure and flows of the whole v2 go in `docs/architecture/KNOWLEDGE.md`.
- Before you change the structure, find the BEP, the `AGENTS.md` and the checks for it in its table.

## Checks

- Run them locally on the changed packages.
- On a PR, CI does not test a package that only imports a changed one: test those locally too.
- A push to `v2` tests every package (`.github/AGENTS.md`).

| Command | Checks |
|---|---|
| `go tool lint run ./<package>` | The code rules. `go tool lint fmt` formats |
| `go test -short ./<package>` | Tests with no external dependency |
| `go generate ./<package>` | Regenerates code. CI runs all of it and fails on a difference |
| `go run ./tools/migrationdeps` | Indirect dependencies on `migrations` |
| `go run ./tools/doclint check --base origin/v2` | Documents |

## Design from the start

Lint checks these, but a late finding means a redesign. Exceptions: `internal/KNOWLEDGE.md`.

- No package variable, `func init()`, blank import or `//go:embed`. Build values in `main` or a function.
- Start goroutines only with the `Group` of `internal/routine`.
- Only `app`, reconcile and runtime base packages, `worker/environment`, `kubernetesenv` and `clients` import it.
- A store or api package starts no goroutine.
- Release a resource in a `defer` right after acquiring it. Move a part that holds one into its own function.
- No `any` or `interface{}` in non-test code of `internal/` and `cmd/`.
- Never list `internal/domain/**` or an entity package in `anyuse.allow`.
- Wrap and return errors. Call `errors.Is`, `As`, `AsType`, `errcode.KindOf` only in boundary packages and tests.
- The boundary packages are listed under `error boundaries` in `.golangci.yml`.
- A function returns at most two results, or three only as `(T, bool, error)`.
- A function takes at most four parameters, `ctx` included.
- Lint does not check the parameter count of interface methods and function literals.

## Rules

- `-short` runs only tests with no external dependency. Skip a test that waits for a DB, a service or real time.
- Do not wait with `time.Sleep` in a `-short` test.
- Put integration tests in `tests/integration/`, each Go file headed `//go:build integration`. CI skips them.
- Do not use `SELECT *`, an `INSERT` without a column list or `COPY`.
- Depend on `migrations` (indirectly or in tests too) only with an entry in `tools/migrationdeps/allowed.go`.
- Do not add an alembic migration to main.
- Do not bypass a hook with `--no-verify`.
- Fix a lint warning and a type error; do not suppress it.
- Use `//nolint` only for a false report of a linter, with the linter name and the reason on the same line.
- A new row's id comes from the DB default `uuid_generate_v7()` via `RETURNING`. In Go, use `uuid.NewV7()`.
- A tunable value is an `Options` field, not a const.
- Add a code rule as a setting of an existing linter; an analyzer only when none fits (`tools/lint/AGENTS.md`).
- Do not create a separate check command or script for a code rule.
- Before you implement something, check the standard library, `go.mod` and what the repository has.
- Write in the PR description why you implemented it yourself.

## Relation to `main`

- `main` takes only bug fixes. `v2` is not synchronized with `main`.
- A `main` PR that fixes the manager, agent or storage proxy carries `require:v2-port`; fix `v2` too.

## Skill index

| Skill | Use when |
|---|---|
| `/knowledge` | Finding or writing `KNOWLEDGE.md` |
| `/bep-guide` | Designing a feature or writing a BEP |
| `/test-guide` | Agreeing scenarios, writing and running tests |
| `/halfstack` | Starting the PostgreSQL for local database tests |
| `/writing` | Writing a document, a PR description or a long code comment |
| `/local-review` | A review from another session before a PR |
| `/submit` | Commit, changelog, PR and CI result |

Skill source: `.claude/skills/{name}/SKILL.md`
